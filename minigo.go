// Package minigo embeds an interpreter for a large subset of Go.
//
// Create an [Engine] and run a function from a directory, import path or file:
//
//	e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
//	v, err := e.Run(ctx, "./script", "Main")
//
// Packages are loaded lazily: imports are located and indexed on demand, initialized
// when a member is first touched, and functions are compiled when first called. Any
// syntactically valid Go source loads; an unsupported construct fails at run time,
// with its position, only if execution reaches it.
//
// An import is answered either by interpreting Go source or by a host-bound package:
// Go values registered with [Engine.Bind], or one of the built-in std intrinsics. A
// bound package shadows source of the same path; [PackageMode] changes that per path.
// A special form, installed with [Engine.RegisterSpecial], is a host handler that
// receives a call's syntax instead of its evaluated arguments.
//
// Script values have type [runtime.Value]; see [github.com/podhmo/minigo/runtime].
//
// Discovery is query-first: use go doc for exact API shape, minigo help for CLI
// behavior, and the live REPL for session visibility. The operator-oriented agent
// guide is not embedded in compiled binaries: https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide
// Examples: https://github.com/podhmo/minigo/tree/main/examples
package minigo

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/podhmo/minigo/internal/inputlog"

	"github.com/podhmo/minigo/internal/assetaudit"
	"github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/builtin"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/execution"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/internal/spike"
	stdlib "github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/typedef"
	"github.com/podhmo/minigo/internal/vm"
	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/syntax"
)

// Engine is a long-lived interpreter instance. It caches loaded packages,
// so values and package state persist across calls on the same Engine;
// use [Engine.NewSession] for isolated state. Create one with [NewEngine].
//
// Do not run calls on one Engine at the same time: they share package state
// and can make each other fail. Give each goroutine its own session.
//
// Engine is split into two embedded groups (M1-1): sharedAssets holds
// the source-derived values every session forked from an engine inherits
// (resolver, file set, AST/index caches, and the construction-time
// configuration), while sessionState holds the per-session interpreter
// state (package/build caches, binds, globals, mutexes). Embedding keeps
// every existing `e.field` access working through promotion; the split
// only makes ownership explicit.
type Engine struct {
	sharedAssets
	sessionState
	td *typedef.Resolver // typedef dispatch machinery (P2-14)
}

// sharedAssets is the source-derived part of an engine. [NewSession]
// copies it, so a fork's scalar fields (out, cwd, resolver, ...) are its
// own — assigning through an Option on a session never rewrites the
// parent's — while the pointer and map members (fset, caches, specials,
// pkgModes) still point at the shared underlying state.
type sharedAssets struct {
	resolver        resolve.Resolver
	resolverInitErr error
	cfg             resolve.BuildConfig
	fset            *token.FileSet
	// pcache shares parsed files across sessions forked from one base
	// engine; entries revalidate against disk by content hash so an
	// edited file is never served stale (see source.ParseCache.Files).
	pcache *source.ParseCache
	// ixcache shares package indexes across those sessions, keyed by
	// the exact parsed file set: one edited file means a new
	// fingerprint and a fresh index (see indexCache).
	ixcache *source.IndexCache

	initMode      InitMode
	specials      *execution.Registry[runtime.SymbolID, runtime.SpecialFunc]
	hostPolicy    func(importPath, symbol string) bool // nil = allow all bound intrinsics
	pkgModes      map[string]PackageMode               // per-path import mode; nil = ModeAuto everywhere
	out           io.Writer                            // print/println/fmt.Print* destination; nil = io.Discard
	cwd           string                               // virtual cwd for os.* path intrinsics (defaults to startDir)
	startDir      string                               // the absolute startDir, whatever the virtual cwd is
	tracebackDir  string                               // display base for relative traceback paths (immutable once built)
	tracebackMode runtime.TracebackMode                // empty inherits MINIGO_TRACEBACK when a Call starts
	args          []string                             // script-visible os.Args; nil = host process argv
	prof          *ScriptProfiler                      // samples script stacks; nil = off
	strictLazy    bool                                 // compile every indexed fact under IndexedOnly
	verifyChunks  bool                                 // run bytecode.Verify/VerifyKinds on every compiled chunk
	assetAudit    bool                                 // hash package AST+index and verify on Call (M3-2; off = no hash cost)
}

// sessionState is the per-session part of an engine: a forked session
// starts with fresh maps so runs never share package state.
type sessionState struct {
	// mainPkg is the package Run entered first — runtime/debug's build
	// info names it.
	mainPkg *runtime.Package

	builtins   *runtime.Env
	fieldPaths *source.FieldPaths // lazily built by fieldPath (M4-1b)

	// typeIntern is the session's TypeID → *runtime.TypeDef table
	// (M4-3b): one canonical descriptor per type identity, so td == td
	// is a correct same-type check inside the session. A forked session
	// gets a fresh table — a re-declared type must never alias the
	// parent's descriptor.
	typeIntern *execution.Intern[runtime.TypeID, *runtime.TypeDef]

	// bindSeq orders bound publishes: bindPublishLocked stamps each
	// publish under e.mu, and bindInternTypedefs stores a typedef only
	// while its publish is still the newest the table saw for that
	// TypeID — a straggling older bind cannot roll the table back past
	// a completed re-Bind.
	bindSeq       uint64
	bindInternMu  sync.Mutex
	bindInternSeq map[runtime.TypeID]uint64

	// srcReplacements pre-seeds selected package-level source functions per
	// package path. Sessions copy host replacement values and reload script
	// replacements from their provenance so package state stays isolated.
	srcReplacements map[string]map[string]sourceReplacement

	mu              sync.Mutex
	tidMemo         sync.Map                    // *runtime.TypeDef -> runtime.TypeID (mint-stable keys)
	pkgs            map[string]*runtime.Package // by import path
	explicitBinds   map[string]bool             // paths published through public Bind
	byDir           map[string]*runtime.Package // synthetic packages by dir
	files           map[string]*runtime.Package // single-file packages by abs path
	names           *bind.Names                 // installed host-bound packages (sessions inherit)
	pending         *bind.Pending               // registered but not yet installed bound packages
	preservePkgs    map[string]bool             // source pkgs kept in e.pkgs during a bound install
	templateFuncMap *runtime.TypeDef            // this session's FuncMap typedef (per-registry; P2-12)
	srcs            map[string]*runtime.Package // source packages SourceOf builds past a bound shadow or a deny mode
	// lenient builds (inspect.DirOf/FileOf/PackageOf) are privately
	// cached — a lenient package in e.pkgs would hide a redeclare error
	// from a later strict load, and a strict package in e.byDir would
	// break the lenient view.
	pkgsLenient  map[string]*runtime.Package
	byDirLenient map[string]*runtime.Package
	filesLenient map[string]*runtime.Package
	links        map[*runtime.Function]linkEntry // //go:linkname resolutions, cached per decl
	// pngFormatRequested records that this session actually loaded image/png;
	// pngFormatRegistered dedupes the source-image registration performed
	// for its host binding. Inherited bound packages alone do not count.
	pngFormatRequested  bool
	pngFormatRegistered bool
	pngFormatMu         sync.Mutex

	// buildMu serializes package construction (locate/parse/index): two
	// goroutines cold-loading the same package converge on one build.
	buildMu sync.Mutex

	// sigMemo remembers interface-satisfaction signature comparisons
	// for every VM of this engine (vm.Hooks.SigMemo).
	sigMemo runtime.SigMemo

	// reflectBind is the reflect binding (see Engine.reflectFacade).
	reflectBind reflectFacade

	// iterSeqTds caches the iter.Seq / iter.Seq2 instantiations intrinsic
	// seqs are tagged with (see iterSeqTd).
}

// Option configures an Engine.
type Option func(*Engine)

// InitMode selects how eagerly packages run their initializers.
type InitMode int

const (
	// GoCompatibleInit runs a package's initializers on first member access
	// (the default): calling into a package or using its variables behaves
	// like Go — vars and init() have run before the member is used. Reading
	// a constant alone does not run them.
	GoCompatibleInit InitMode = iota
	// LazyInit answers member queries without running initializers: types
	// and function signatures materialize while var/const/init side effects
	// stay pending. Useful when a tool wants names/types without execution.
	LazyInit
)

// WithBuildConfig sets GOOS/GOARCH/build tags for file selection.
func WithBuildConfig(cfg resolve.BuildConfig) Option {
	return func(e *Engine) { e.cfg = cfg }
}

// WithInitMode sets the [InitMode]. The default is [GoCompatibleInit].
func WithInitMode(m InitMode) Option {
	return func(e *Engine) { e.initMode = m }
}

// PackageMode selects how an import path is satisfied.
type PackageMode int

const (
	// ModeAuto answers an import with a bound host package when one is
	// registered, else falls back to lazy source interpretation.
	ModeAuto PackageMode = iota
	// ModeSource forces source interpretation, bypassing a bound shadow:
	// the package is located, parsed, and indexed as if it were unbound.
	ModeSource
	// ModeDeny rejects the import outright — the script's import fails
	// with a clear error instead of half-working or trapping later.
	ModeDeny
)

// WithPackageModes sets the [PackageMode] for specific import paths.
// Paths not listed use [ModeAuto].
func WithPackageModes(modes map[string]PackageMode) Option {
	return func(e *Engine) { e.pkgModes = modes }
}

// WithAllowedRoots restricts scripts to the given directories: entry points
// and imported source packages must live inside one of the roots (see
// [resolve.BuildConfig.AllowedRoots]). Script file access is confined to
// the paths resolved at engine creation. Later symlink changes cannot
// expand that scope. Script paths resolve ".." after symlinks. Host
// capabilities that escape the roots (environment, argv, os/exec) are omitted.
func WithAllowedRoots(roots ...string) Option {
	return func(e *Engine) { e.cfg.AllowedRoots = roots }
}

// WithHostPolicy gates which bound host symbols are visible to scripts.
// When allow returns false the symbol is left out, so a script referencing
// it gets "undefined". It applies to every bound package, both std
// intrinsics and packages registered with [Engine.Bind].
func WithHostPolicy(allow func(importPath, symbol string) bool) Option {
	return func(e *Engine) { e.hostPolicy = allow }
}

// TaskOutputWriter is an optional interface for the writer passed to
// [WithOutput]. Output paths that know the calling script goroutine use
// WriteTask instead of Write; a nil task is the root script goroutine.
// Output reached through host code without caller context still uses Write.
//
// The writer must remain safe for concurrent use when script goroutines
// run in parallel.
type TaskOutputWriter = runtime.TaskOutputWriter

// WithOutput sets the writer that print/println and fmt.Print/Printf/Println
// write to. The default is [io.Discard], so script output is silent unless an
// output is set. A [TaskOutputWriter] receives the calling script task when known.
func WithOutput(w io.Writer) Option {
	return func(e *Engine) { e.out = w }
}

// WithArgs sets the script-visible os.Args, so flag.Parse inside a script
// sees only its own flags. argv[0] is the program name, as in Go. Nil (the
// default) keeps the host process argv.
func WithArgs(argv []string) Option {
	return func(e *Engine) { e.args = argv }
}

// WithStrictLazyCompile compiles under IndexedOnly: an indexed fact
// whose package is not yet indexed defers to run time instead of
// triggering a build at compile time — the M4-8 strict lazy mode.
func WithStrictLazyCompile() Option {
	return func(e *Engine) { e.strictLazy = true }
}

// WithBytecodeVerify runs the bytecode verifier on every chunk the
// engine compiles (P4-1b): stack depths via [bytecode.Verify], slot
// kinds via [bytecode.VerifyKinds]. A malformed chunk fails the
// compile with the verifier's diagnostics — a debug option, off by
// default so bad generated code still runs for production sessions.
func WithBytecodeVerify() Option {
	return func(e *Engine) { e.verifyChunks = true }
}

// WithAssetAudit enables the opt-in asset audit (M3-2): the engine
// fingerprints every built package's AST + index and re-verifies the
// fingerprint in [Engine.Call], erroring when a shared asset was
// mutated since load. Off by default — hashing a real package costs
// roughly 1-1.6 s (see references/ownership.md).
func WithAssetAudit() Option {
	return func(e *Engine) { e.assetAudit = true }
}

// WithWorkingDir sets the engine's virtual working directory: relative
// paths in a script's os and path/filepath calls resolve against it, and
// os.Getwd reports it. The host process does not chdir; scripts still see
// the real directory through host.Getwd. The default is the startDir given
// to [NewEngine].
func WithWorkingDir(dir string) Option {
	return func(e *Engine) {
		if abs, err := filepath.Abs(dir); err == nil {
			e.cwd = abs
		}
	}
}

// WorkingDir reports the virtual working directory set by [WithWorkingDir].
// Host integrations use it as the default directory for subprocesses.
func (e *Engine) WorkingDir() string { return e.cwd }

// fsPath maps a script-visible path to a host path: relative paths anchor
// at the engine's virtual cwd, and the result is checked against
// AllowedRoots (per-call — the restricted-mode policy lives here, not in
// symbol gating, so file APIs are available but confined).
func (e *Engine) fsPath(p string) (string, error) {
	// Keep the spelling meaningful to the host os calls: os.Stat("")
	// must fail ENOENT, lstat("d/f/") must fail ENOTDIR, and ".." after
	// a symlink resolves after the link rather than lexically before it.
	if p == "" {
		return "", nil
	}
	if !filepath.IsAbs(p) {
		if e.cwd == string(filepath.Separator) {
			p = e.cwd + p
		} else {
			p = e.cwd + string(filepath.Separator) + p
		}
	}
	if err := e.cfg.CheckPath(p); err != nil {
		return "", err
	}
	return p, nil
}

// NewEngine creates an engine. Import paths resolve against the go.mod or
// go.work found from startDir; the module context is fixed here. A directory
// ref owned by a nested module is rejected rather than retargeting the
// context. [Engine.WithResolver] replaces the resolver.
func NewEngine(startDir string, opts ...Option) *Engine {
	e := &Engine{
		sharedAssets: sharedAssets{
			fset:     token.NewFileSet(),
			pcache:   source.NewParseCache(),
			ixcache:  source.NewIndexCache(),
			specials: execution.NewRegistry[runtime.SymbolID, runtime.SpecialFunc](),
		},
		sessionState: sessionState{
			pkgs:            map[string]*runtime.Package{},
			explicitBinds:   map[string]bool{},
			byDir:           map[string]*runtime.Package{},
			files:           map[string]*runtime.Package{},
			filesLenient:    map[string]*runtime.Package{},
			names:           bind.NewNames(),
			pending:         bind.NewPending(),
			srcs:            map[string]*runtime.Package{},
			pkgsLenient:     map[string]*runtime.Package{},
			byDirLenient:    map[string]*runtime.Package{},
			typeIntern:      execution.NewIntern[runtime.TypeID, *runtime.TypeDef](),
			bindInternSeq:   map[runtime.TypeID]uint64{},
			srcReplacements: map[string]map[string]sourceReplacement{},
		},
	}
	for _, o := range opts {
		o(e)
	}
	e.cfg = e.cfg.PinAllowedRoots()
	if abs, err := filepath.Abs(startDir); err == nil {
		e.startDir = abs
	}
	if e.cwd == "" {
		e.cwd = e.startDir
	}
	if e.tracebackDir == "" {
		e.tracebackDir = e.cwd
	}
	e.builtins = builtin.Env(bindEnv{e})
	e.initTypedefResolver()
	res, err := resolve.NewGoScanResolver(startDir, e.cfg)
	if err != nil {
		// Keep the construction error instead of storing a typed nil in the
		// resolver interface: the first use can then fail with its cause.
		e.resolverInitErr = err
	} else {
		e.resolver = res
	}
	e.fieldPaths = fieldPathService(e)
	e.registerStdlib()
	return e
}

// newVM wires a VM to this engine's hooks.
func (e *Engine) newVM() *vm.VM {
	return &vm.VM{H: vm.Hooks{
		FilePaths:         bindEnv{e},
		Prof:              e.prof.vmProfiler(),
		Builtin:           e.builtins.Get,
		BuiltinNames:      e.builtins.Names,
		Materialize:       e.materialize,
		CompileExpr:       e.compileExpr,
		ConstEval:         compile.ConstExprValue,
		CompileScopedExpr: e.compileScopedExpr,
		Special: func(id runtime.SymbolID) (runtime.SpecialFunc, bool) {
			e.mu.Lock()
			defer e.mu.Unlock()
			h, ok := e.specials.Lookup(id)
			return h, ok
		},
		MethodsOf:        e.td.MethodsOfValue,
		MethodSetOf:      e.td.MethodSetOfValue,
		IfaceReqs:        e.td.IfaceReqs,
		IfaceSigs:        e.td.IfaceSigReqs,
		MethodFuncsOf:    e.td.MethodFuncsOfValue,
		MethodInfoOf:     e.td.MethodInfoOfValue,
		TypeMethodFuncs:  e.td.MethodSet,
		TypeMethodInfoOf: e.td.TypeMethodInfoU,
		SigMemo:          &e.sigMemo,

		ElemOf:           e.td.ElemOf,
		TypeMethods:      e.td.TypeMethods,
		Underlying:       e.td.Underlying,
		AliasOf:          e.td.AliasOf,
		FieldTypes:       e.td.FieldTypes,
		ResolveType:      e.td.ResolveTypeRef,
		FieldPath:        e.fieldPath,
		InternTypedef:    e.internTypedef,
		TypeIDOf:         e.typeIDOf,
		DeferredType:     e.td.DeferredTypeOf,
		DeferredConst:    e.td.ConstExprOf,
		DeferredValueTyp: e.td.ValueTypOf,
		HostTwin:         e.hostTwin,
		TimeLocal:        e.timeLocal,
		Linkname:         e.linknameTarget,
		HostErr:          hostbridge.HostErrOf,
		ReflectType:      e.reflectTypeValue,
		CwdAbs:           e.cwdAbs,
		TracebackAbs:     e.tracebackAbs,
		TracebackMode:    e.traceMode,
	}}
}

// initTypedefResolver wires the typedef-dispatch resolver with this
// engine's deps — called by NewEngine and NewSession so forked sessions
// get a resolver bound to their own caches, not the parent's.
func (e *Engine) initTypedefResolver() {
	e.td = typedef.New(typedef.Deps{
		Materialize:   func(pkg *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) { return e.materialize(pkg, d) },
		InternTypedef: e.internTypedef,
		HostTwin:      e.hostTwin,
		Builtins:      e.builtins,
		LoadPath:      e.loadPath,
	})
}

// compileExpr compiles an eval fragment under this engine's laziness
// policy; compileFunc is the per-function compile hook materialization
// stamps onto Function.Compile.
func (e *Engine) compileExpr(pkg *runtime.Package, file *syntax.File, x ast.Expr) (*bytecode.Chunk, error) {
	ch, err := compile.ExprStrict(pkg, file, x, e.strictLazy)
	if err != nil || !e.verifyChunks || ch == nil {
		return ch, err
	}
	if verr := e.verifyChunk(ch); verr != nil {
		return nil, fmt.Errorf("eval fragment in %s: %w", pkg.Path, verr)
	}
	return ch, nil
}

func (e *Engine) compileScopedExpr(pkg *runtime.Package, file *syntax.File, x ast.Expr, locals, upvals map[string]int) (*bytecode.Chunk, error) {
	ch, err := compile.ExprScopedStrict(pkg, file, x, locals, upvals, e.strictLazy)
	if err != nil || !e.verifyChunks || ch == nil {
		return ch, err
	}
	if verr := e.verifyChunk(ch); verr != nil {
		return nil, fmt.Errorf("scoped expression in %s: %w", pkg.Path, verr)
	}
	return ch, nil
}

func (e *Engine) compileFunc(fn *runtime.Function) error {
	// a generic instantiation compiles once per distinct binds: every
	// call of an inferred generic mints a fresh Function and fresh
	// typedef copies, so the cache keys on the declaration plus each
	// bind's TypeID (M4-6b) — same-typed instantiations share the chunk.
	var key string
	if len(fn.Binds) > 0 && fn.Pkg != nil {
		key = e.instKey(fn)
		if key != "" {
			if ch, hit := runtime.InstChunk(fn.Pkg, key); hit {
				fn.Chunk = ch
				return nil
			}
		}
	}
	var err error
	if impl := stdlib.MethodImpl(fn); impl != nil {
		err = compile.HostFunc(fn, impl)
	} else if e.strictLazy {
		err = compile.FuncStrict(fn)
	} else {
		err = compile.Func(fn)
	}
	if err != nil {
		return err
	}
	if e.verifyChunks && fn.Chunk != nil {
		if verr := e.verifyChunk(runtime.ConcreteChunk(fn.Chunk)); verr != nil {
			return fmt.Errorf("%s: %w", fn.Name, verr)
		}
	}
	// store only after the chunk passed verification — a rejected chunk
	// must not satisfy a later instantiation's lookup.
	if key != "" {
		runtime.SetInstChunk(fn.Pkg, key, fn.Decl, fn.Binds, fn.Chunk)
	}
	return nil
}

// verifyChunk runs the verifiers over a compiled chunk and every nested
// function reachable through its constants (P4-1b): function-literal
// protos and lazy member functions land there as *runtime.Function
// values, so one walk covers every chunk a compile produced.
func (e *Engine) verifyChunk(ch *bytecode.Chunk) error {
	if _, err := bytecode.Verify(ch); err != nil {
		return err
	}
	if _, err := bytecode.VerifyKinds(ch); err != nil {
		return err
	}
	for _, cv := range ch.Consts {
		if fn, ok := cv.(*runtime.Function); ok && fn.Chunk != nil && runtime.ConcreteChunk(fn.Chunk) != ch {
			if err := e.verifyChunk(runtime.ConcreteChunk(fn.Chunk)); err != nil {
				return fmt.Errorf("%s: %w", fn.Name, err)
			}
		}
	}
	return nil
}

// fieldPathService builds the FieldPaths adapter over this engine's
// lazy index — assigned in NewEngine/NewSession so the VM hook is
// race-free across script goroutines.
func fieldPathService(e *Engine) *source.FieldPaths {
	return source.NewFieldPaths(&source.IndexSource{
		IndexedFunc: func(path string) *index.Index {
			e.mu.Lock()
			defer e.mu.Unlock()
			if p := e.pkgs[path]; p != nil && runtime.IndexReady(p) {
				return runtime.ConcreteIndex(p.Index)
			}
			return nil
		},
		PackageNameFunc: func(path string) (string, error) {
			return e.packageNameFrom(context.Background(), "", path)
		},
		LoadFunc: func(path string) (*index.Index, error) {
			p, err := e.loadPathFrom(context.Background(), "", path)
			if err != nil || p == nil {
				return nil, err
			}
			runtime.WaitIndexed(p)
			return runtime.ConcreteIndex(p.Index), nil
		},
	})
}

// fieldPath implements the VM's FieldPath hook (M4-1b): the declared
// index path of a selector's field inside td's struct shape, answered
// through internal/source's FieldPaths adapter over the engine's lazy
// index. decided=false keeps the value-level member search.
func (e *Engine) fieldPath(td *runtime.TypeDef, name string) (runtime.FieldPath, bool, bool) {
	if e.fieldPaths == nil {
		return runtime.FieldPath{}, false, false
	}
	key := e.fieldPathID(td)
	switch path, kind := e.fieldPaths.ReadOnly(td, name, key); kind {
	case source.FieldPathFound:
		return path, true, true
	case source.FieldPathMissing:
		return runtime.FieldPath{}, false, true
	}
	return runtime.FieldPath{}, false, false
}

// fieldPathID uses the components of typeIDOfSlow's source key directly
// when there are no type arguments. Transient copies share a declaration
// but deliberately have no entry of their own in tidMemo.
func (e *Engine) fieldPathID(td *runtime.TypeDef) source.FieldPathID {
	if td == nil || len(td.LocalTypes) != 0 || runtime.TypeExpr(td) == nil {
		return source.FieldPathID{}
	}
	if td.File != nil && td.Pkg != nil && len(td.TParams) == 0 && len(td.Binds) == 0 && len(td.OuterArgs) == 0 {
		switch {
		case td.Kind == runtime.KindStruct && td.Spec != nil && td.Spec.TypeParams == nil:
			return source.FieldPathID{ID: td.Pkg.Path, File: td.File, Pos: td.Spec.Pos()}
		case td.Kind == runtime.KindPointer && td.Spec == nil:
			if key, ok := e.fieldPaths.PointeeID(td); ok {
				return key
			}
		}
	}
	// Aliases, instantiations (including copies without TParams), and
	// captured outer arguments still need the engine's full identity.
	if id := e.typeIDOf(td); id != "" && id != "?" {
		return source.FieldPathID{ID: string(id)}
	}
	return source.FieldPathID{}
}

// timeLocal implements the VM's TimeLocal hook.
func (e *Engine) timeLocal() *time.Location {
	e.mu.Lock()
	p := e.pkgs["time"]
	e.mu.Unlock()
	if p == nil || p.Globals == nil {
		return time.Local
	}
	v, ok := p.Globals.Get("Local")
	if !ok {
		return time.Local
	}
	if c, ok := v.(*runtime.Cell); ok {
		v = c.Elem
	}
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.GoValue:
		if loc, ok := x.V.(*time.Location); ok {
			return loc
		}
	case nil, runtime.Nil, *runtime.TypedNil:
		return time.UTC // what a Time takes a nil Location for
	}
	return time.Local
}

// hostTwin implements the VM's HostTwin hook: the typedef this engine
// holds for the named host type rt. A source-built package (go/ast,
// io/fs) answers with its own declaration of the same name; a bound one
// with its bound typedef when that boxes rt. Packages nothing has
// imported yet answer nil: a value of a type from a package no script
// imports needs no twin, and a type check must not load one.
func (e *Engine) hostTwin(rt reflect.Type) *runtime.TypeDef {
	if rt == nil || rt.Name() == "" || rt.PkgPath() == "" {
		return nil
	}
	if p := e.hostPackageOf(rt.PkgPath()); p != nil {
		// published before it is parsed (import cycles): another
		// goroutine may still be filling Index and the scopes
		runtime.WaitIndexed(p)
		if p.Index != nil {
			td, err := e.td.ResolveTypeRef(&runtime.TypeDef{Pkg: p}, ast.NewIdent(rt.Name()))
			if err != nil || !hostbridge.HostNamedIs(rt, td) {
				return nil
			}
			return td
		}
		if p.Globals != nil {
			if v, ok := p.Globals.Get(rt.Name()); ok {
				if td := hostTwinBox(rt, v); td != nil {
					return td
				}
			}
		}
	}
	// a bound package is registered under the path it was bound as —
	// not the host type's own pkgpath — and its typedef may carry a
	// bound name that is not the Go type's (a lib.T bound typedef
	// boxing a host starPtrT): scan the bound packages' typedefs for
	// the one boxing rt. Only misses reach here, so the walk stays
	// off the resolved path.
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, bp := range e.pkgs {
		if !runtime.IndexReady(bp) {
			// a package still being indexed publishes Index and scopes
			// unsynchronized — skip it; bound packages are born ready.
			continue
		}
		if bp.Index != nil || bp.Globals == nil {
			continue
		}
		for _, name := range bp.Globals.Names() {
			v, ok := bp.Globals.Peek(name)
			if !ok {
				continue
			}
			if td := hostTwinBox(rt, v); td != nil {
				return td
			}
		}
	}
	return nil
}

// hostTwinBox reports whether v is a bound typedef that boxes the host
// type rt: a bound named basic (time.Month, time.Duration) boxes rt as
// its scalar payload, and a bound host type boxes rt — or a pointer to
// it, the way *T boxes ride a T typedef.
func hostTwinBox(rt reflect.Type, v runtime.Value) *runtime.TypeDef {
	td, ok := v.(*runtime.TypeDef)
	if !ok {
		return nil
	}
	if td.HostScalar != nil {
		if reflect.TypeOf(td.HostScalar) == rt {
			return td
		}
		return nil
	}
	if td.HostNew == nil {
		return nil
	}
	if ht := runtime.HostType(td); ht == rt || (ht.Kind() == reflect.Pointer && ht.Elem() == rt) {
		return td
	}
	return nil
}

type linkEntry struct {
	v   runtime.Value
	ok  bool
	err error
}

// linknameTarget implements the VM's Linkname hook: a bodiless
// declaration carrying `//go:linkname local importpath.symbol` is wired
// to that target's real implementation — stdlib internals like
// net/http's readMIMEHeader (which links to net/textproto's) otherwise
// compile to the zero-return shim and silently lose parsed data. A
// one-arg directive exports the local name only, so it resolves nothing.
func (e *Engine) linknameTarget(vc runtime.ScriptCaller, fn *runtime.Function) (runtime.Value, bool, error) {
	if fn == nil || fn.Decl == nil || fn.Decl.Body != nil || fn.Decl.Doc == nil {
		return nil, false, nil
	}
	e.mu.Lock()
	if e.links == nil {
		e.links = map[*runtime.Function]linkEntry{}
	}
	if ent, found := e.links[fn]; found {
		e.mu.Unlock()
		return ent.v, ent.ok, ent.err
	}
	e.mu.Unlock()

	var spec string
	for _, c := range fn.Decl.Doc.List {
		line := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		if !strings.HasPrefix(line, "go:linkname") {
			continue
		}
		if f := strings.Fields(line); len(f) == 3 {
			spec = f[2]
		}
	}
	var v runtime.Value
	var lerr error
	ok := false
	// a two-arg directive's target spells importpath.name — the package
	// path may be a bare GOROOT element (runtime.rand), so only the
	// trailing ".name" split marks the member.
	if i := strings.LastIndex(spec, "."); i > 0 {
		p, err := e.Package(context.Background(), spec[:i])
		if err != nil {
			lerr = err
		} else {
			v, lerr = runtime.MemberIn(p, spec[i+1:], e.materialize, runtime.InitCallerOf(vc), func(f *runtime.Function) error {
				_, rerr := vc.Call(f, nil)
				return rerr
			})
			ok = lerr == nil && v != nil
		}
	}
	e.mu.Lock()
	e.links[fn] = linkEntry{v: v, ok: ok, err: lerr}
	e.mu.Unlock()
	return v, ok, lerr
}

// NewSession returns an engine with the same configuration (resolver,
// options, bindings and special forms) but an empty package cache, so
// repeated or concurrent runs get isolated package state. Load packages
// through the session that calls them. Bindings are copied: a later
// [Engine.Bind] on e does not reach the session. Special forms are
// shared: a later [Engine.RegisterSpecial] on either engine affects both.
// Parsed source files are shared too, keyed by content hash: a session
// reloading a package re-parses only files that changed on disk, so a
// reload after an edit always sees the new source.
func (e *Engine) NewSession() *Engine {
	s := &Engine{
		// sessions copy the parent's source-derived assets: a cached
		// file's Pos values stay valid in the session, and a preview
		// reload re-parses only files whose content changed. Copying the
		// struct keeps scalar config (out, cwd, resolver, ...) per-session
		// — an Option applied to a session must not rewrite the parent —
		// while the fset/cache/map members still share their contents.
		sharedAssets: e.sharedAssets,
		sessionState: sessionState{
			pkgs:            map[string]*runtime.Package{},
			explicitBinds:   map[string]bool{},
			byDir:           map[string]*runtime.Package{},
			files:           map[string]*runtime.Package{},
			names:           bind.NewNames(),
			pending:         bind.NewPending(),
			srcs:            map[string]*runtime.Package{},
			pkgsLenient:     map[string]*runtime.Package{},
			byDirLenient:    map[string]*runtime.Package{},
			filesLenient:    map[string]*runtime.Package{},
			typeIntern:      execution.NewIntern[runtime.TypeID, *runtime.TypeDef](),
			bindInternSeq:   map[runtime.TypeID]uint64{},
			srcReplacements: map[string]map[string]sourceReplacement{},
		},
	}
	s.builtins = builtin.Env(bindEnv{s})
	s.initTypedefResolver()
	s.fieldPaths = fieldPathService(s)
	s.registerStdlib()
	// sessions inherit the parent's host bindings: a script importing a
	// custom bound package must resolve identically in the new session.
	// Intrinsic packages the session already bound itself keep the
	// session version — their builtins close over the session engine
	// and its package cache, so e.g. inspect.PackageOf observes the
	// session's (patched) packages, not the parent's copy. Paths the
	// session still holds pending for lazy install skip the copy too:
	// the parent's package there carries builtins closing over the
	// parent engine (a session's os.Chdir would move the parent's cwd).
	// An explicit parent Bind still wins: it is host-supplied rather
	// than the session's lazy intrinsic table.
	e.mu.Lock()
	replacementReloads := e.copySourceReplacementsLocked(s)
	for path := range e.explicitBinds {
		s.explicitBinds[path] = true
	}
	e.names.Each(func(path string, p *runtime.Package) bool {
		if !s.names.Bound(path) && (!s.pending.Registered(path) || s.explicitBinds[path]) {
			s.names.Set(path, p)
			s.pkgs[path] = p
		}
		return true
	})
	e.mu.Unlock()
	s.reloadSourceReplacements(replacementReloads)
	return s
}

// Result holds a script value that [Result.As] decodes into a Go value.
type Result struct {
	V runtime.Value
}

// RunResult differs from [Engine.Run] only in wrapping the value in a
// [Result], for decoding into a Go value with [Result.As].
func (e *Engine) RunResult(ctx context.Context, ref, fnName string, args ...runtime.Value) (*Result, error) {
	v, err := e.Run(ctx, ref, fnName, args...)
	if err != nil {
		return nil, err
	}
	return &Result{V: v}, nil
}

// As stores the result into dst, which must be a pointer. Scalars assign
// when the types agree; script structs, slices and maps are decoded by
// field name and index.
func (r *Result) As(dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return fmt.Errorf("As: dst must be a non-nil pointer")
	}
	return assignReflect(rv.Elem(), r.V)
}

// assignCompactBytes copies a compact byte backing into a host uint8
// slice destination without materializing one runtime value per byte.
func assignCompactBytes(dst, out reflect.Value, x *runtime.Slice) bool {
	bs, ok := x.Bytes()
	if !ok || dst.Type().Elem() != reflect.TypeFor[byte]() {
		return false
	}
	reflect.Copy(out, reflect.ValueOf(bs))
	dst.Set(out)
	return true
}

// assignReflect copies a minigo value into a reflect-visible destination.
func assignReflect(dst reflect.Value, v runtime.Value) error {
	if !dst.CanSet() {
		return fmt.Errorf("cannot set %s", dst.Type())
	}
	switch x := v.(type) {
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		switch dst.Kind() {
		case reflect.Ptr, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface, reflect.UnsafePointer:
			dst.SetZero()
			return nil
		}
		return fmt.Errorf("cannot assign nil to %s", dst.Type())
	case *runtime.Cell:
		if dst.Kind() == reflect.Ptr {
			p := reflect.New(dst.Type().Elem())
			if err := assignReflect(p.Elem(), x.Elem); err != nil {
				return err
			}
			dst.Set(p)
			return nil
		}
		return assignReflect(dst, x.Elem)
	case *runtime.Named:
		return assignReflect(dst, x.V)
	case *runtime.Struct:
		if dst.Kind() != reflect.Struct {
			return fmt.Errorf("cannot assign struct to %s", dst.Type())
		}
		for i, name := range x.Def.Fields {
			if name == "" {
				continue
			}
			fld := dst.FieldByName(name)
			if !fld.IsValid() {
				continue
			}
			if err := assignReflect(fld, x.Fields[i]); err != nil {
				return fmt.Errorf("field %s: %w", name, err)
			}
		}
		return nil
	case *runtime.Slice:
		if dst.Kind() != reflect.Slice {
			return fmt.Errorf("cannot assign slice to %s", dst.Type())
		}
		out := reflect.MakeSlice(dst.Type(), int(x.Len()), int(x.Len()))
		if assignCompactBytes(dst, out, x) {
			return nil
		}
		for i, el := range x.Elems() {
			if err := assignReflect(out.Index(i), el); err != nil {
				return err
			}
		}
		dst.Set(out)
		return nil
	case *runtime.Map:
		if dst.Kind() != reflect.Map {
			return fmt.Errorf("cannot assign map to %s", dst.Type())
		}
		out := reflect.MakeMap(dst.Type())
		for k, mv := range x.Pairs {
			kv := reflect.New(dst.Type().Key()).Elem()
			if err := assignReflect(kv, k); err != nil {
				return err
			}
			vv := reflect.New(dst.Type().Elem()).Elem()
			if err := assignReflect(vv, mv); err != nil {
				return err
			}
			out.SetMapIndex(kv, vv)
		}
		dst.Set(out)
		return nil
	case *runtime.GoValue:
		gv := reflect.ValueOf(x.V)
		if gv.IsValid() && gv.Type().AssignableTo(dst.Type()) {
			dst.Set(gv)
			return nil
		}
		return fmt.Errorf("cannot assign %T to %s", x.V, dst.Type())
	case *runtime.Tuple:
		return fmt.Errorf("cannot assign tuple to %s", dst.Type())
	default:
		gv := reflect.ValueOf(v)
		if gv.IsValid() && gv.Type().AssignableTo(dst.Type()) {
			dst.Set(gv)
			return nil
		}
		if gv.IsValid() && gv.Type().ConvertibleTo(dst.Type()) &&
			(gv.Kind() >= reflect.Int && gv.Kind() <= reflect.Float64 || gv.Kind() == reflect.String || gv.Kind() == reflect.Bool) {
			dst.Set(gv.Convert(dst.Type()))
			return nil
		}
		return fmt.Errorf("cannot assign %T to %s", v, dst.Type())
	}
}

// RegisterSpecial makes id a special form: a call `pkgAlias.Name(args...)`
// that resolves to id does not evaluate its arguments; h runs instead, at
// run time, with the call's syntax. Register before running scripts that
// call it.
func (e *Engine) RegisterSpecial(id runtime.SymbolID, h runtime.SpecialFunc) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.specials.Register(id, h)
}

// WithResolver replaces the resolver in place and returns e.
func (e *Engine) WithResolver(r resolve.Resolver) *Engine {
	e.resolver = r
	e.resolverInitErr = nil
	return e
}

func (e *Engine) resolverUnavailableError() error {
	if e.resolverInitErr != nil {
		return fmt.Errorf("resolver initialization failed: %w", e.resolverInitErr)
	}
	return errors.New("no resolver configured")
}

// Package loads ref, an import path, directory or .go file, without
// initializing it, and caches it on e. ref resolves as a script import
// would: a host-bound path yields the bound package, while
// [Engine.SourceOf] loads its source. Pass the package to [Engine.Call]
// to run a member.
func (e *Engine) Package(ctx context.Context, ref string) (*runtime.Package, error) {
	if resolve.LooksLikeDir(ref) || isGoFile(ref) {
		return e.loadDir(ctx, ref)
	}
	return e.loadPath(ctx, ref)
}

// isGoFile reports whether ref names a .go file: like the go command, a
// ref ending in ".go" is a file, never an import path, so a bare
// `minigo run main.go` works and a missing one reports a missing file.
func isGoFile(ref string) bool {
	return strings.HasSuffix(ref, ".go")
}

// Call calls the member name of pkg, initializing the package first if
// needed. Goroutines started by package init or by the call are torn down
// when Call returns.
//
// Calls that overlap need separate sessions (see [Engine.NewSession]): on
// one Engine, a Call can fail because another one ends or holds a mutex.
//
// Arguments are copied into script values — an int becomes a script int,
// a []string a *runtime.Slice, an unnamed map a *runtime.Map — so script
// writes do not reach the host value. A named map or struct stays boxed so
// its methods remain callable.
func (e *Engine) Call(ctx context.Context, pkg *runtime.Package, name string, args ...runtime.Value) (runtime.Value, error) {
	// dev-time guard (M3-1): a package built by another session carries
	// that session's globals, init results and materialized values —
	// running it here would alias state across sessions.
	if pkg.Owner != nil && pkg.Owner != e {
		return nil, fmt.Errorf("minigo: package %q belongs to a different session", pkg.Path)
	}
	if e.assetAudit {
		// a concurrently-loading package writes AssetHash inside
		// indexFiles; wait for indexing to finish so the read cannot
		// race the write (and so a half-built package is still audited
		// — skipping on "" would let one slip through).
		runtime.WaitIndexed(pkg)
	}
	if e.assetAudit && pkg.AssetHash != "" {
		h, err := assetaudit.HashPackage(e.fset, pkg.Files, runtime.ConcreteIndex(pkg.Index))
		if err != nil {
			return nil, err
		}
		if h != pkg.AssetHash {
			return nil, fmt.Errorf("minigo: asset audit: package %q mutated since load", pkg.Path)
		}
	}
	// one Call = one process = one root VM: concurrent Calls never share
	// interpreter state, and lazy inits triggered inside the run join this
	// run's process scope through the per-call runner below.
	vmm := e.newVM()
	vmm.EnsureProc()
	defer vmm.ReleaseProc()
	defer vmm.StopProcOnContext(ctx)()
	member, err := runtime.MemberV(pkg, name, e.materialize, func(fn *runtime.Function) error {
		_, err := vmm.Call(fn, nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	// host arguments cross as snapshots: a []string arrives as a *runtime.Slice
	// instead of trapping "cannot use []string as []string" in the callee's param coerce.
	sargs := make([]runtime.Value, len(args))
	for i, a := range args {
		sargs[i] = vm.SnapshotOf(a)
	}
	// the host boundary reports the payload: a Named int64 leaves the
	// interpreter as a plain int64, like fmt's %v inside the script.
	r, err := vmm.Call(member, sargs)
	return runtime.Unwrap(r), err
}

// Run loads ref with [Engine.Package] and calls fnName(args...) with
// [Engine.Call]. An empty fnName calls main. The first package Run
// loads becomes the main package that runtime/debug.ReadBuildInfo reports.
func (e *Engine) Run(ctx context.Context, ref, fnName string, args ...runtime.Value) (runtime.Value, error) {
	pkg, err := e.Package(ctx, ref)
	if err != nil {
		return nil, err
	}
	return e.callMain(ctx, pkg, fnName, args...)
}

// modinfo answers runtime/debug's linker-provided build info the way a
// `go run` binary carries it: the main package path and its module at
// version (devel), framed by the 16-byte sentinels ReadBuildInfo strips.
// Dependencies are not listed. Outside Run (no main package) it reports
// "" — ReadBuildInfo then answers ok=false, like a test binary.
func (e *Engine) modinfo() string {
	if e.mainPkg == nil {
		return ""
	}
	var b strings.Builder
	if strings.HasPrefix(e.mainPkg.Path, "<file>") {
		// `go run file.go` builds command-line-arguments with no main
		// module
		b.WriteString("path\tcommand-line-arguments\n")
	} else {
		b.WriteString("path\t" + e.mainPkg.Path + "\n")
	}
	if mod := resolve.ModulePath(e.mainPkg.Dir); mod != "" && !strings.HasPrefix(e.mainPkg.Path, "<file>") {
		// a main package outside the cwd's module (`go run dep/cmd/x`)
		// is stamped with the version the cwd module requires
		version := "(devel)"
		if resolve.ModulePath(e.cwd) != mod {
			if v, ok := resolve.RequiredVersion(e.cwd, mod); ok {
				version = v
			}
		}
		b.WriteString("mod\t" + mod + "\t" + version + "\t\n")
	}
	const sentinel = "0123456789abcdef" // any 16 bytes: only the length matters
	return sentinel + b.String() + sentinel
}

// BindOption configures a single [Engine.Bind] registration.
type BindOption func(*bindConfig)

type bindConfig struct {
	name string
}

// BindAs sets the declared package name of a bound package: the
// identifier an unaliased import refers to it by. Without it Bind uses the
// last import-path element, which is wrong whenever the package clause
// differs from it (github.com/yuin/goldmark-alert declares package alert,
// gopkg.in/yaml.v3 declares yaml, example.com/lib/v2 declares lib).
func BindAs(name string) BindOption {
	return func(c *bindConfig) { c.name = name }
}

var runtimePkgPath = reflect.TypeOf(runtime.Nil{}).PkgPath()

func lastElem(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[i+1:]
		}
	}
	return path
}

// ---- loading ----

func (e *Engine) loadPath(ctx context.Context, path string) (*runtime.Package, error) {
	return e.loadPathMode(ctx, "", path, false)
}

// loadPathLenient is inspect.PackageOf's view: like loadDirLenient it
// must read source that would not compile (redeclared decls stay
// visible), so misses build into the lenient caches — a canonical
// package already in e.pkgs still answers, as the object scripts see.
func (e *Engine) loadPathLenient(ctx context.Context, path string) (*runtime.Package, error) {
	return e.loadPathMode(ctx, "", path, true)
}

// loadPathFrom resolves path as imported from the package in fromDir —
// resolver vendoring (e.g. GOROOT's src/vendor) keys off the importer's
// location, so interpreted packages pass their own Dir through.
func (e *Engine) loadPathFrom(ctx context.Context, fromDir, path string) (*runtime.Package, error) {
	return e.loadPathMode(ctx, fromDir, path, false)
}

func (e *Engine) loadPathMode(ctx context.Context, fromDir, path string, lenient bool) (*runtime.Package, error) {
	p, err := e.loadPathModeImpl(ctx, fromDir, path, lenient)
	// A concurrent source load can answer its published shell here; a nil
	// index means the host binding only once indexing has finished.
	if err == nil && path == "image/png" && runtime.IndexReady(p) && p.Index == nil {
		e.mu.Lock()
		e.pngFormatRequested = true
		e.mu.Unlock()
	}
	return p, err
}

// sourceCacheEntry answers whether a cached package is a source build that a
// ModeSource lookup may use. A package whose indexing has not finished is
// certainly a source build — bound packages are never marked indexing — and
// may answer an import cycle; once indexing finishes, its Index can be read
// through the gate's synchronization.
func sourceCacheEntry(p *runtime.Package) bool {
	return !runtime.IndexReady(p) || p.Index != nil
}

func (e *Engine) loadPathModeImpl(ctx context.Context, fromDir, path string, lenient bool) (*runtime.Package, error) {
	mode := e.pkgModes[path]
	if mode == ModeDeny {
		return nil, fmt.Errorf("minigo: import of %q denied by package policy", path)
	}
	if mode != ModeSource {
		e.installBound(path)
	}
	e.mu.Lock()
	if p, ok := e.pkgs[path]; ok && (mode != ModeSource || sourceCacheEntry(p)) {
		// a ModeSource path answers only from a source-built package —
		// a bound shadow (unindexed) falls through to the build.
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()

	if e.resolver == nil {
		return nil, fmt.Errorf("minigo: %w; cannot import %q", e.resolverUnavailableError(), path)
	}
	meta, err := e.resolver.Locate(ctx, fromDir, path)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", path, err)
	}
	return e.buildPackage(meta, lenient)
}

// packageNameFrom reports the name in the package clause of path as
// imported from fromDir, without building the package: a package already
// built from source answers from its Name; anything else is located,
// which reads only the files' headers. A bound package with no source to
// locate is an error, so callers fall back to the path-tail guess.
func (e *Engine) packageNameFrom(ctx context.Context, fromDir, path string) (string, error) {
	if e.pkgModes[path] == ModeDeny {
		return "", fmt.Errorf("minigo: import of %q denied by package policy", path)
	}
	e.mu.Lock()
	p, ok := e.pkgs[path]
	e.mu.Unlock()
	// a package's clause name is fixed at construction — host-bound
	// packages included, which never grow an AST index — so a published
	// entry answers without locating source. Under a forced source mode
	// the bound shadow is bypassed, like loadPathFrom's own pick: only
	// an indexed source entry speaks for the package.
	mode := e.pkgModes[path]
	if ok && p != nil && p.Name != "" && (mode != ModeSource || (runtime.IndexReady(p) && p.Index != nil)) {
		return p.Name, nil
	}
	// A bound package that is not installed yet has the name bindTable gives
	// it. Locating its source instead would read every file of the package.
	if mode != ModeSource && e.pending.Registered(path) {
		return lastElem(path), nil
	}
	if e.resolver == nil {
		return "", fmt.Errorf("minigo: %w; cannot locate %q", e.resolverUnavailableError(), path)
	}
	meta, err := e.resolver.Locate(ctx, fromDir, path)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", path, err)
	}
	return meta.Name, nil
}

func (e *Engine) loadDir(ctx context.Context, dir string) (*runtime.Package, error) {
	return e.loadDirMode(ctx, dir, false)
}

// loadDirLenient is inspect.DirOf's view: it must enumerate decls that
// would not compile, like duplicate methods, so its package indexes
// without the redeclaration check.
func (e *Engine) loadDirLenient(ctx context.Context, dir string) (*runtime.Package, error) {
	return e.loadDirMode(ctx, dir, true)
}

func (e *Engine) loadDirMode(ctx context.Context, dir string, lenient bool) (*runtime.Package, error) {
	e.mu.Lock()
	byDir := e.byDir
	if lenient {
		byDir = e.byDirLenient
	}
	if p, ok := byDir[dir]; ok {
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()

	if e.resolver == nil {
		return nil, fmt.Errorf("minigo: %w; cannot locate directory %q", e.resolverUnavailableError(), dir)
	}
	meta, err := e.resolver.LocateDir(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("resolve dir %q: %w", dir, err)
	}
	return e.buildPackage(meta, lenient)
}

// SourceOf differs from [Engine.Package] only for a host-bound path: it
// loads the Go source instead of returning the bound package. Script
// imports keep getting the bound package. It is meant for reading code,
// so a [ModeDeny] package mode, which stops imports, does not stop
// SourceOf from loading a path's source.
func (e *Engine) SourceOf(ctx context.Context, path string) (*runtime.Package, error) {
	// Bound packages answer lookups through e.pkgs (with a nil index), so
	// the source package is built into a private cache — never e.pkgs or
	// e.byDir — to keep the bound package answering real imports. A denied
	// path takes the same private build: deny gates imports, not reading,
	// and the private cache keeps the denied package out of the stores
	// [Engine.Package] and DirOf answer from.
	e.mu.Lock()
	installed := e.names.Bound(path)
	denied := e.pkgModes[path] == ModeDeny
	e.mu.Unlock()
	if !installed && !e.pending.Registered(path) && !denied {
		return e.loadPath(ctx, path)
	}
	e.mu.Lock()
	if p, ok := e.srcs[path]; ok {
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()
	if e.resolver == nil {
		return nil, fmt.Errorf("minigo: %w; cannot load source of %q", e.resolverUnavailableError(), path)
	}
	meta, err := e.resolver.Locate(ctx, "", path)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", path, err)
	}
	if e.pkgModes[meta.ImportPath] != ModeSource {
		e.installBound(meta.ImportPath)
	}
	e.buildMu.Lock()
	defer e.buildMu.Unlock()
	p := e.newPackage(meta.ImportPath, meta.Name, meta.Dir)
	p.Standard = meta.Standard
	p.Lang = meta.Lang
	p.GoFiles = meta.GoFiles
	files, failed, err := e.pcache.Files(e.fset, meta.GoFiles, meta.Lang)
	if err != nil {
		runtime.FailLoad(p)
		return nil, fmt.Errorf("parse %s: %w", failed, err)
	}
	if err := e.indexFiles(p, files, true); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if q, ok := e.srcs[path]; ok {
		return q, nil
	}
	e.srcs[path] = p
	return p, nil
}

// buildPackage runs the pipeline Locate->Parse->Index for one package.
// Initialize stays lazy (Bootstrap hook). lenient relaxes the index's
// redeclaration check for inspect callers that must see duplicates.
func (e *Engine) buildPackage(meta *resolve.PackageMeta, lenient bool) (*runtime.Package, error) {
	spike.NoteBuildDuringCompile()
	if e.pkgModes[meta.ImportPath] == ModeDeny {
		return nil, fmt.Errorf("minigo: import of %q denied by package policy", meta.ImportPath)
	}
	if e.pkgModes[meta.ImportPath] != ModeSource {
		e.installBound(meta.ImportPath)
	}
	// serialize whole builds so two goroutines cold-loading the same
	// package converge on one object (the indexed gate closes in
	// indexFiles for concurrent member access)
	e.buildMu.Lock()
	defer e.buildMu.Unlock()

	// lenient builds live in their own caches: publishing a lenient
	// package into e.pkgs would hide a redeclare error from a later
	// strict load, and a strict package under e.byDir would make
	// inspect.DirOf's lenient view answer the wrong object.
	pkgs, byDir := e.pkgs, e.byDir
	if lenient {
		pkgs, byDir = e.pkgsLenient, e.byDirLenient
	}

	e.mu.Lock()
	if p, ok := pkgs[meta.ImportPath]; ok && (e.pkgModes[meta.ImportPath] != ModeSource || sourceCacheEntry(p)) {
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()

	p := e.newPackage(meta.ImportPath, meta.Name, meta.Dir)
	p.Standard = meta.Standard
	p.Lang = meta.Lang
	p.GoFiles = meta.GoFiles
	// publish before parsing to make import cycles convergent
	e.mu.Lock()
	pkgs[meta.ImportPath] = p
	if meta.Dir != "" && !strings.HasPrefix(meta.ImportPath, resolve.FileImportPrefix) {
		// the first package of a directory keeps it: minigo test loads the
		// external test package (foo_test) after foo, from the same one.
		if _, taken := byDir[meta.Dir]; !taken {
			byDir[meta.Dir] = p
		}
	}
	e.mu.Unlock()

	files, failed, err := e.pcache.Files(e.fset, meta.GoFiles, meta.Lang)
	if err != nil {
		runtime.FailLoad(p)
		runtime.FinishIndexing(p)
		return nil, fmt.Errorf("parse %s: %w", failed, err)
	}
	if err := e.indexFiles(p, files, lenient); err != nil {
		return nil, err
	}
	return p, nil
}

// newPackage builds a Package shell wired to this engine (Parsed state).
func (e *Engine) newPackage(path, name, dir string) *runtime.Package {
	p := &runtime.Package{
		Path:         path,
		Name:         name,
		Dir:          dir,
		PackageImage: runtime.PackageImage{Fset: e.fset},
		PackageInstance: runtime.PackageInstance{
			LazyInit: e.initMode == LazyInit,
			Globals:  runtime.NewEnv(),
			HostVars: hostVars[path],
			Scopes:   map[*syntax.File]map[string]*runtime.ImportRef{},
			Imports:  map[*syntax.File][]*runtime.ImportRef{},
			Specials: e.specials,
			Types:    sourceTypeResolver{e.td},
			Owner:    e,
			// host-side init runs on a fresh VM on the caller's goroutine —
			// sharing a VM between goroutines is not safe
			RunInit: func(fn *runtime.Function) error {
				_, err := e.newVM().Call(fn, nil)
				return err
			},
		},
	}
	runtime.MarkIndexed(p)
	return p
}

// indexFiles finishes a package over already-selected files: declaration
// index, file-by-name map, per-file import scopes, and the lazy initializer
// hook. Directory discovery and build-constraint filtering happen upstream.
func (e *Engine) indexFiles(p *runtime.Package, files []*syntax.File, lenient bool) (err error) {
	// the indexed gate closes however this returns; record a load failure
	// first so a released waiter cannot initialize a still-Parsed shell
	defer func() {
		if err != nil {
			runtime.FailLoad(p)
		}
		runtime.FinishIndexing(p)
	}()
	p.Files = files
	p.FileByName = map[string]*syntax.File{}
	for _, sf := range files {
		p.FileByName[sf.Name] = sf
	}

	// language-version gate: files under a versioned module may only use
	// features their effective -lang reaches (see syntax.CheckLang)
	declared := syntax.DeclaredKinds(files)
	for _, sf := range files {
		if err := syntax.CheckLang(e.fset, sf, declared); err != nil {
			return err
		}
	}

	ix, err := e.ixcache.IndexFor(files, lenient)
	if err != nil {
		var re *index.RedeclError
		if errors.As(err, &re) {
			if re.Method {
				// gc: `method T.M already declared at <file>:<line>:<col>`
				return fmt.Errorf("%s: method %s already declared at %s", p.Fset.Position(re.Pos), re.Name, p.Fset.Position(re.PrevPos))
			}
			return fmt.Errorf("%s: %s\n\t%s: other declaration of %s", p.Fset.Position(re.Pos), re, p.Fset.Position(re.PrevPos), re.Name)
		}
		return fmt.Errorf("index %s: %w", p.Path, err)
	}
	p.Index = ix
	if e.assetAudit {
		h, err := assetaudit.HashPackage(e.fset, p.Files, ix)
		if err != nil {
			return err
		}
		p.AssetHash = h
	}

	// file-scope import refs
	for _, sf := range files {
		m := map[string]*runtime.ImportRef{}
		for _, imp := range sf.Imports {
			if imp.Path == "C" {
				// the cgo pseudo-package: the interpreter cannot link
				// native code, so fail the load up front instead of
				// trapping later on an unresolvable `C.foo` reference.
				// Directory walks never reach here — the resolver drops
				// cgo files from GoFiles like _test.go files; this fires
				// only for a file named explicitly (LoadFile, :load, run).
				return fmt.Errorf("%s: cgo is not supported: import %q", p.Fset.Position(imp.Pos), imp.Path)
			}
			ref := &runtime.ImportRef{
				Path:  imp.Path,
				Alias: imp.Alias,
				Load:  func(path string) (*runtime.Package, error) { return e.loadPathFrom(context.Background(), p.Dir, path) },
				LocateName: func(path string) (string, error) {
					return e.packageNameFrom(context.Background(), p.Dir, path)
				},
			}
			p.Imports[sf] = append(p.Imports[sf], ref)
			if imp.Alias != "_" && imp.Alias != "." {
				m[imp.LocalName()] = ref
			}
		}
		p.Scopes[sf] = m
	}

	p.Bootstrap = e.bootstrap
	p.ConstBootstrap = e.bootstrapConsts
	e.installSourceReplacements(p)
	runtime.CompleteIndexing(p)
	return nil
}

// LoadFile loads a single file as a package, ignoring its siblings and
// build constraints, so a file guarded by `//go:build codegen` or a script
// outside any package can be an entry point; [Engine.LoadDirScope] also
// loads the siblings. Its imports resolve normally, but nothing can
// import the file's package. [WithAllowedRoots] applies to the file's
// directory.
func (e *Engine) LoadFile(ctx context.Context, filename string) (*runtime.Package, error) {
	return e.loadFileMode(ctx, filename, false)
}

// loadFileLenient is inspect.FileOf's view: like DirOf it must show a
// file whose decls would not compile, so it builds leniently into its
// own cache — a strict `minigo run file.go` still rejects redeclares.
func (e *Engine) loadFileLenient(ctx context.Context, filename string) (*runtime.Package, error) {
	return e.loadFileMode(ctx, filename, true)
}

func (e *Engine) loadFileMode(ctx context.Context, filename string, lenient bool) (*runtime.Package, error) {
	abs, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	files := e.files
	if lenient {
		files = e.filesLenient
	}
	if p, ok := files[abs]; ok {
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()

	if err := e.cfg.CheckDir(filepath.Dir(abs)); err != nil {
		return nil, err
	}
	e.buildMu.Lock()
	defer e.buildMu.Unlock()
	inputlog.Path(abs)
	lang := resolve.ModuleLang(filepath.Dir(abs))
	sfs, failed, err := e.pcache.Files(e.fset, []string{abs}, lang)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", failed, err)
	}
	sf := sfs[0]

	p := e.newPackage("<file>"+filepath.ToSlash(abs), sf.AST.Name.Name, filepath.Dir(abs))
	p.Lang = lang
	p.GoFiles = []string{abs}
	if err := e.indexFiles(p, []*syntax.File{sf}, lenient); err != nil {
		return nil, err
	}

	// Publish only once the package is fully indexed: file packages cannot
	// be imported back, so nothing needs the early visibility that
	// buildPackage's import cycles do.
	e.mu.Lock()
	if q, ok := files[abs]; ok {
		e.mu.Unlock()
		return q, nil
	}
	files[abs] = p
	e.mu.Unlock()
	return p, nil
}

// LoadDirScope differs from [Engine.LoadFile] in also loading the file's
// non-test sibling .go files of the same package, ignoring build
// constraints, so a file guarded by `//go:build task` still sees the rest
// of its package. Unlike LoadFile and [Engine.Package] the result is not
// cached; each call reloads the directory.
func (e *Engine) LoadDirScope(ctx context.Context, filename string) (*runtime.Package, error) {
	abs, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(abs)
	if err := e.cfg.CheckDir(dir); err != nil {
		return nil, err
	}
	e.buildMu.Lock()
	defer e.buildMu.Unlock()

	// the named file's package clause defines the scope: siblings keep
	// only files declaring the same package name. Filename invisibility
	// (_GOOS/_GOARCH suffixes, _test.go, _/.-prefixed) applies like a
	// real package load; //go:build constraints do not.
	inputlog.Unknown("LoadDirScope")
	gofiles, err := resolve.FileScopeFiles(dir, abs, e.cfg)
	if err != nil {
		return nil, fmt.Errorf("reading package dir %s: %w", dir, err)
	}
	pkgName, err := packageName(e.fset, abs)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}
	lang := resolve.ModuleLang(dir)
	files, failed, err := e.pcache.Files(e.fset, gofiles, lang)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", failed, err)
	}
	p := e.newPackage("<dir>"+filepath.ToSlash(dir), pkgName, dir)
	p.Lang = lang
	p.GoFiles = gofiles
	if err := e.indexFiles(p, files, false); err != nil {
		return nil, err
	}
	return p, nil
}

// packageName reads just a file's package clause.
func packageName(fset *token.FileSet, abs string) (string, error) {
	f, err := parser.ParseFile(fset, abs, nil, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	return f.Name.Name, nil
}

// RunFiles loads a go-run-style list of named .go files as a single
// command-line-arguments package — `go run a.go b.go` semantics — and
// calls fnName(args...) with [Engine.Call]. An empty fnName calls main.
// A single file behaves like [Engine.Run] on it.
func (e *Engine) RunFiles(ctx context.Context, files []string, fnName string, args ...runtime.Value) (runtime.Value, error) {
	pkg, err := e.packageFiles(ctx, files)
	if err != nil {
		return nil, err
	}
	return e.callMain(ctx, pkg, fnName, args...)
}

// callMain shares Run/RunFiles' tail: default fnName, the first-run
// main-package pin (modinfo reads it), then Call.
func (e *Engine) callMain(ctx context.Context, pkg *runtime.Package, fnName string, args ...runtime.Value) (runtime.Value, error) {
	if fnName == "" {
		fnName = "main"
	}
	if e.mainPkg == nil {
		e.mainPkg = pkg
	}
	return e.callValidatedMain(ctx, pkg, fnName, args...)
}

// callValidatedMain applies the command-line-arguments compile checks that
// lazy member compilation would otherwise never reach, then dispatches Call.
func (e *Engine) callValidatedMain(ctx context.Context, pkg *runtime.Package, fnName string, args ...runtime.Value) (runtime.Value, error) {
	// A program spelled as named .go files cannot carry the assembly or cgo
	// file that would implement a bodiless declaration, so gc rejects such a
	// declaration even when main never calls it. //go:linkname remains the
	// toolchain-supported exception.
	if strings.HasPrefix(pkg.Path, resolve.FileImportPrefix) {
		if err := validateFileProgramBodies(pkg); err != nil {
			return nil, err
		}
	}
	return e.Call(ctx, pkg, fnName, args...)
}

func validateFileProgramBodies(pkg *runtime.Package) error {
	var b strings.Builder
	for _, sf := range pkg.Files {
		linknamed := map[string]bool{}
		for _, group := range sf.AST.Comments {
			for _, c := range group.List {
				fields := strings.Fields(c.Text)
				if len(fields) > 1 && fields[0] == "//go:linkname" {
					linknamed[fields[1]] = true
				}
			}
		}
		for _, decl := range sf.AST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body != nil || linknamed[fn.Name.Name] {
				continue
			}
			fmt.Fprintf(&b, "%s: missing function body\n", pkg.Fset.Position(fn.Name.Pos()))
		}
	}
	if b.Len() == 0 {
		return nil
	}
	return errors.New(strings.TrimSuffix(b.String(), "\n"))
}

func (e *Engine) packageFiles(ctx context.Context, files []string) (*runtime.Package, error) {
	if len(files) == 1 {
		return e.Package(ctx, files[0])
	}
	if e.resolver == nil {
		return nil, fmt.Errorf("minigo: %w; cannot load a file list", e.resolverUnavailableError())
	}
	fr, ok := e.resolver.(resolve.FileListResolver)
	if !ok {
		return nil, fmt.Errorf("minigo: cannot load a file list: resolver %T lacks LocateFiles", e.resolver)
	}
	meta, err := fr.LocateFiles(ctx, files)
	if err != nil {
		return nil, err
	}
	return e.buildPackage(meta, false)
}

// RunFile is [Engine.LoadFile] followed by [Engine.Call]. An empty fnName
// calls main. Unlike [Engine.Run], which also accepts a .go file, it does
// not set the main package that runtime/debug.ReadBuildInfo reports.
func (e *Engine) RunFile(ctx context.Context, filename, fnName string, args ...runtime.Value) (runtime.Value, error) {
	if fnName == "" {
		fnName = "main"
	}
	pkg, err := e.LoadFile(ctx, filename)
	if err != nil {
		return nil, err
	}
	return e.Call(ctx, pkg, fnName, args...)
}

// bootstrap runs the synthetic __init__ function of a package via run —
// the runner supplied by whoever triggered initialization, so init code
// executes on the triggering VM (a spawned goroutine's member access
// runs init on that goroutine's VM, joining its process).
func (e *Engine) bootstrap(p *runtime.Package, run func(*runtime.Function) error) error {
	for _, sf := range p.Files {
		for _, ref := range p.Imports[sf] {
			// slog's init reads a variable of log/internal that log's init
			// sets, so using a member of log comes too late
			if ref.Alias != "_" && (p.Path != "log/slog" || ref.Path != "log") {
				continue
			}
			imported, err := runtime.MaterializeImport(ref)
			if err != nil {
				return fmt.Errorf("initialize import %q: %w", ref.Path, err)
			}
			if err := runtime.EnsureReadyIn(imported, runtime.InitCallerFor(p), run); err != nil {
				return fmt.Errorf("initialize import %q: %w", ref.Path, err)
			}
		}
	}
	ch, err := compile.InitFuncStrict(p, e.strictLazy)
	if err != nil {
		return err
	}
	if e.verifyChunks {
		if verr := e.verifyChunk(ch); verr != nil {
			return fmt.Errorf("%s.__init__: %w", p.Name, verr)
		}
	}
	e.bindCompiles(p, ch)
	fn := &runtime.Function{Pkg: p, Name: p.Name + ".__init__", Chunk: ch, PkgInit: true}
	if err := run(fn); err != nil {
		return err
	}
	return e.registerHostHashes(p)
}

// bootstrapConsts runs the const-only initializer of a package via run —
// constants bind without the var initializers or init() funcs (a constant
// needs no init). A package whose const specs reference vars or funcs has
// no const-only path: ConstInitFunc reports nil and the caller falls back
// to the full initializer.
func (e *Engine) bootstrapConsts(p *runtime.Package, run func(*runtime.Function) error) error {
	ch, err := compile.ConstInitFuncStrict(p, e.strictLazy)
	if err != nil {
		return err
	}
	if ch == nil {
		return fmt.Errorf("package %s: const specs need the full initializer", p.Name)
	}
	if e.verifyChunks {
		if verr := e.verifyChunk(ch); verr != nil {
			return fmt.Errorf("%s.__consts__: %w", p.Name, verr)
		}
	}
	e.bindCompiles(p, ch)
	fn := &runtime.Function{Pkg: p, Name: p.Name + ".__consts__", Chunk: ch, ConstOnly: true}
	return run(fn)
}

// bindCompiles attaches the compile hook to *runtime.Function constants
// that still need lazy compilation. Function-literal protos carry their
// chunk already (eager compile) and have no Decl — hooking them would
// re-run compile.Func on a nil Decl.
func (e *Engine) bindCompiles(p *runtime.Package, ch *bytecode.Chunk) {
	for _, cv := range ch.Consts {
		if fn, ok := cv.(*runtime.Function); ok {
			fn.Pkg = p
			if fn.Decl != nil && fn.Chunk == nil {
				fn.Compile = e.compileFunc
			}
		}
	}
}

func (e *Engine) materialize(pkg *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
	return runtime.MatCache(pkg, d, e.materializeOne)
}

func (e *Engine) materializeOne(pkg *runtime.Package, od runtime.IndexedDecl) (runtime.Value, error) {
	d := runtime.ConcreteDecl(od)
	switch d.Kind {
	case index.FuncDecl:
		// a bodiless declaration (//go:noescape assembly stub) or compiler
		// intrinsic with a registered host impl materializes as the impl
		// itself — the zero-return shim would silently drop every result.
		if v, ok := stdlib.AsmImpl(pkg, d.Name, d.Func.Body == nil); ok {
			return e.tagDeclResults(pkg, d, v), nil
		}
		if d.Func.Body == nil && pkg.Path == "runtime/debug" && d.Name == "modinfo" {
			return &runtime.BuiltinFunc{Name: "runtime/debug.modinfo", Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
				return e.modinfo(), nil
			}}, nil
		}
		fn := &runtime.Function{Pkg: pkg, File: d.File, Decl: d.Func, Name: d.Name,
			TParams:      typedef.TypeParamNames(d.Func.Type.TypeParams),
			TConstraints: typedef.TypeParamConstraints(d.Func.Type.TypeParams),
			Compile:      e.compileFunc}
		if pkg.Path == "image" && (d.Name == "Decode" || d.Name == "DecodeConfig") {
			return e.pngAwareImageFunc(fn, d.Name), nil
		}
		return fn, nil
	case index.TypeDecl:
		return e.typeDefOf(pkg, d)
	case index.ConstDecl, index.VarDecl:
		// values appear in Globals at package init; reaching here means the
		// name was never bound (e.g. blank var) — return nil rather than fail.
		return runtime.NIL, nil
	default:
		return nil, fmt.Errorf("cannot materialize %s", d.Name)
	}
}

// tagDeclResults wraps a host implementation substituted for a bodiless
// declaration so its results carry the declared types — the interpreted
// decl would answer tagged values, but a host fn returns bare ones. An
// untagged result poisons `c :=` inference: `c := addVV(...)` records
// int where gc declares Word, and a later `c = addVW(...)` (a named
// big.Word result) traps on the slot's stale tag. Result types that do
// not resolve — a type parameter like maps.clone's M — pass through,
// as do interface results.
func (e *Engine) tagDeclResults(pkg *runtime.Package, d *index.Decl, v runtime.Value) runtime.Value {
	bf, ok := v.(*runtime.BuiltinFunc)
	if !ok || d.Func.Type == nil || d.Func.Type.Results == nil {
		return v
	}
	var exprs []ast.Expr
	for _, res := range d.Func.Type.Results.List {
		for range max(len(res.Names), 1) {
			exprs = append(exprs, res.Type)
		}
	}
	if len(exprs) == 0 {
		return v
	}
	ctx := &runtime.TypeDef{Pkg: pkg}
	tds := make([]*runtime.TypeDef, len(exprs))
	for i, x := range exprs {
		if td, err := e.td.ResolveTypeRef(ctx, x); err == nil && td != nil && td.Kind != runtime.KindInterface {
			tds[i] = td
		}
	}
	impl := bf.Fn
	tag := *bf
	tag.Fn = func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		res, err := impl(vc, args)
		if err != nil {
			return nil, err
		}
		if len(tds) == 1 {
			if tds[0] == nil {
				return res, nil
			}
			if cv, err := vc.Convert(tds[0], res); err == nil {
				return cv, nil
			}
			return res, nil
		}
		tp, ok := res.(*runtime.Tuple)
		if !ok {
			return res, nil
		}
		elems := make([]runtime.Value, len(tp.Elems))
		for i, el := range tp.Elems {
			if i < len(tds) && tds[i] != nil {
				if cv, err := vc.Convert(tds[i], el); err == nil {
					el = cv
				}
			}
			elems[i] = el
		}
		return &runtime.Tuple{Elems: elems}, nil
	}
	return &tag
}

func (e *Engine) typeDefOf(pkg *runtime.Package, d *index.Decl) (runtime.Value, error) {
	ts := d.Spec.(*ast.TypeSpec)
	td := &runtime.TypeDef{Pkg: pkg, Name: d.Name, File: d.File, Spec: ts,
		TParams:      typedef.TypeParamNames(ts.TypeParams),
		TConstraints: typedef.TypeParamConstraints(ts.TypeParams),
		Anon:         ts.Type}
	runtime.SetTypeShape(td, ts.Type)
	if t, ok := ts.Type.(*ast.Ident); ok {
		// `type E error` declares an interface-based named type: the
		// ident resolves in package scope, so a shadowed builtin name
		// (`type error = int`) is not mistaken for the interface.
		td.IfaceBase = identSpecIface(pkg, t, 0)
	}
	if ts.Assign.IsValid() {
		td.Kind = runtime.KindAlias
	}
	// methods
	if info, ok := runtime.ConcreteIndex(pkg.Index).Types[d.Name]; ok && len(info.Methods) > 0 {
		td.Methods = map[string]*runtime.Function{}
		for name, md := range info.Methods {
			td.Methods[name] = e.methodFunc(pkg, d.Name, md)
		}
	}
	return td, nil
}

// identSpecIface reports whether the ident of a `type X <id>` decl
// resolves to an interface type in pkg scope: a declared name follows
// its spec (chasing `type E error`-style ident chains), a builtin
// `error`/`any` answers directly, and a shadowed builtin name does
// not. depth bounds the chain walk.
func identSpecIface(pkg *runtime.Package, id *ast.Ident, depth int) bool {
	if depth > 8 {
		return false
	}
	if pkg != nil && pkg.Index != nil {
		if tdi := runtime.ConcreteIndex(pkg.Index).Types[id.Name]; tdi != nil && tdi.Decl != nil {
			if ts, ok := tdi.Decl.Spec.(*ast.TypeSpec); ok {
				switch u := ts.Type.(type) {
				case *ast.InterfaceType:
					return true
				case *ast.Ident:
					return identSpecIface(pkg, u, depth+1)
				}
			}
			return false
		}
	}
	return id.Name == "error" || id.Name == "any"
}

// methodFunc builds the runtime.Function for one method decl — shared by
// typeDefOf (index materialization) and the REPL's :pin method grafts.
func (e *Engine) methodFunc(pkg *runtime.Package, recv string, md *index.Decl) *runtime.Function {
	_, ptrRecv := md.Func.Recv.List[0].Type.(*ast.StarExpr)
	return &runtime.Function{
		Pkg: pkg, File: md.File, Decl: md.Func, Name: recv + "." + md.Name,
		Recv: recv, PtrRecv: ptrRecv, Compile: e.compileFunc,
		// Go 1.27 generic methods: `func (l List[E]) Map[R any](...)`
		// — the method's own type params ride alongside the receiver's.
		TParams:      typedef.TypeParamNames(md.Func.Type.TypeParams),
		TConstraints: typedef.TypeParamConstraints(md.Func.Type.TypeParams),
	}
}
