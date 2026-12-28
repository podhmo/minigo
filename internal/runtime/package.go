package runtime

import (
	"fmt"
	"go/ast"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/execution"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/namesuggest"
	"github.com/podhmo/minigo/syntax"
)

// CompiledChunk is the opaque handle runtime exposes for compiled code.
// Only interpreter implementation packages may recover the concrete
// bytecode representation with ConcreteChunk.
type CompiledChunk interface{ RuntimeCompiledChunk() }

// PackageIndex is the opaque handle runtime exposes for a package's
// declaration table. Only interpreter implementation packages may recover
// the concrete index representation with ConcreteIndex.
type PackageIndex interface{ RuntimePackageIndex() }

// IndexedDecl is the opaque handle runtime exposes for one indexed
// declaration. Only interpreter implementation packages may recover the
// concrete declaration with ConcreteDecl.
type IndexedDecl interface{ RuntimeIndexedDecl() }

// ConcreteChunk returns c's bytecode representation. It accepts nil.
func ConcreteChunk(c CompiledChunk) *bytecode.Chunk {
	ch, _ := c.(*bytecode.Chunk)
	return ch
}

// ConcreteIndex returns ix's index representation. It accepts nil.
func ConcreteIndex(ix PackageIndex) *index.Index {
	x, _ := ix.(*index.Index)
	return x
}

// ConcreteDecl returns d's indexed declaration representation. It accepts nil.
func ConcreteDecl(d IndexedDecl) *index.Decl {
	x, _ := d.(*index.Decl)
	return x
}

// Env maps names to values: a package's globals ([Package.Globals]) or
// the predeclared builtins. It is safe for concurrent use, as script
// goroutines read and write the same globals.
type Env struct {
	mu sync.RWMutex
	m  map[string]Value
	// gen bumps on every binding change (and on Touch): the VM's
	// per-site global caches stay valid only while it is unchanged.
	gen atomic.Uint64
}

// NewEnv creates an empty Env.
func NewEnv() *Env { return &Env{m: map[string]Value{}} }

// Get returns the value bound to name; ok is false when name is unbound.
// It builds a [Deferred] binding, which may load packages: a caller that
// holds an engine lock, or that scans bindings it was not asked for, uses
// [Env.Peek].
func (e *Env) Get(name string) (Value, bool) {
	v, ok := e.Peek(name)
	if d, is := v.(*Deferred); is {
		return d.value(), true
	}
	return v, ok
}

// Peek is [Env.Get] without building: a deferred binding answers its
// *[Deferred].
func (e *Env) Peek(name string) (Value, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	v, ok := e.m[name]
	return v, ok
}

// Deferred is a binding whose value is built when it is first read. A
// host-bound package uses it for a member that comes from Go source, so
// that importing the package does not load the source.
type Deferred struct {
	value func() Value
}

// NewDeferred returns a binding that calls build once, on the first read.
func NewDeferred(build func() Value) *Deferred {
	return &Deferred{value: sync.OnceValue(build)}
}

// Set binds name to v.
func (e *Env) Set(name string, v Value) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.m[name] = v
	e.gen.Add(1)
}

// SetNew binds name to v unless it is bound already, and returns what name
// is bound to: goroutines that bind the same name at once agree on one value.
func (e *Env) SetNew(name string, v Value) Value {
	e.mu.Lock()
	defer e.mu.Unlock()
	if old, ok := e.m[name]; ok {
		return old
	}
	e.m[name] = v
	e.gen.Add(1)
	return v
}

// CellOf returns the cell that holds name, moving a value bound without
// one into a new cell. It is nil when name is not bound.
func (e *Env) CellOf(name string) *Cell {
	built, _ := e.Get(name) // builds a deferred binding, outside the lock
	e.mu.Lock()
	defer e.mu.Unlock()
	v, ok := e.m[name]
	if !ok {
		return nil
	}
	if c, ok := v.(*Cell); ok {
		return c
	}
	if _, deferred := v.(*Deferred); !deferred {
		built = v
	}
	c := &Cell{Elem: built}
	e.m[name] = c
	e.gen.Add(1)
	return c
}

// Delete removes the binding for name, if present.
func (e *Env) Delete(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.m, name)
	e.gen.Add(1)
}

// Gen reports the binding generation: it changes whenever a binding is
// set or deleted, or [Env.Touch] is called. Caches keyed on the env stay
// valid while it is unchanged.
func (e *Env) Gen() uint64 { return e.gen.Load() }

// Touch invalidates caches keyed on [Env.Gen] without changing a binding.
// Call it after changing what names resolve to around the env, such as a
// package's file scopes, imports or index.
func (e *Env) Touch() { e.gen.Add(1) }

// Names lists the bound names in no particular order.
func (e *Env) Names() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]string, 0, len(e.m))
	for k := range e.m {
		out = append(out, k)
	}
	return out
}

// ImportRef is one import declaration of a source file. The imported
// package is loaded lazily: [ImportRef.Materialize] loads it up to [Indexed] without
// initializing it, and it is initialized when a script first uses one of
// its members.
type ImportRef struct {
	Path  string
	Alias string // "", "_", ".", or an identifier

	// AllNames bypasses the exported-name gate on member selection — the
	// REPL's :cd uses it so a pseudo dot-import can see unexported decls.
	AllNames bool

	// Load materializes the package to Indexed state (injected by loader).
	Load func(path string) (*Package, error)

	// LocateName reports the name in the imported package's package
	// clause without parsing or indexing the package (injected by
	// loader). nil leaves [ImportRef.PackageName] to the path-tail guess.
	LocateName func(path string) (string, error)

	once sync.Once
	pkg  *Package
	err  error
	done atomic.Bool // set once Materialize has run

	nameOnce sync.Once
	name     string
	nameDone atomic.Bool
}

// PackageName returns the name the imported package declares in its
// package clause — the name an unaliased import binds, which may differ
// from the path's last element (gopkg.in/yaml.v3 declares yaml). It asks
// LocateName once and caches the answer; it never materializes the
// package. When the package cannot be located it falls back to the
// path-tail guess of [syntax.Import.LocalName]. The alias is ignored.
func ImportPackageName(r *ImportRef) string {
	r.nameOnce.Do(func() {
		if r.LocateName != nil {
			if n, err := r.LocateName(r.Path); err == nil && n != "" {
				r.name = n
				r.nameDone.Store(true)
				return
			}
		}
		r.name = (&syntax.Import{Path: r.Path}).LocalName()
		r.nameDone.Store(true)
	})
	return r.name
}

// PeekImportPackageName reports the cached package-clause answer without
// asking LocateName. done is false when nothing has probed the real name
// yet — the lazy-loading distinction tests need, since the probe itself
// is metadata work an untouched import should never incur.
func PeekImportPackageName(r *ImportRef) (name string, done bool) {
	if !r.nameDone.Load() {
		return "", false
	}
	return r.name, true
}

// PeekImportState reports the non-triggering state of pkg's refs to path:
// whether any ref was materialized, whether any package-clause name was
// probed, and whether the path appears among pkg's imports at all.
func PeekImportState(pkg *Package, path string) (materialized, nameProbed, found bool) {
	if pkg == nil {
		return false, false, false
	}
	for _, refs := range pkg.Imports {
		for _, ref := range refs {
			if ref == nil || ref.Path != path {
				continue
			}
			found = true
			if _, done := PeekImport(ref); done {
				materialized = true
			}
			if _, done := PeekImportPackageName(ref); done {
				nameProbed = true
			}
		}
	}
	return materialized, nameProbed, found
}

// Materialize loads the imported package up to [Indexed] (parsed and
// indexed, not initialized) through Load. Only the first call loads; later
// calls return the same result.
func MaterializeImport(r *ImportRef) (*Package, error) {
	r.once.Do(func() {
		defer func() {
			// a panic inside Load still consumes the once — record it as an
			// error so later calls report the failure instead of (nil, nil).
			if pr := recover(); pr != nil {
				r.pkg, r.err = nil, fmt.Errorf("import %s: %v", r.Path, pr)
				panic(pr)
			}
		}()
		if r.Load == nil {
			r.err = fmt.Errorf("no loader for import %q", r.Path)
			return
		}
		r.pkg, r.err = r.Load(r.Path)
		r.done.Store(true)
	})
	return r.pkg, r.err
}

// Peek returns the package only when [ImportRef.Materialize] has
// already run and succeeded — it never triggers a load. (false, _) just
// means "not materialized yet", not "the package does not exist".
func PeekImport(r *ImportRef) (*Package, bool) {
	if !r.done.Load() {
		return nil, false
	}
	return r.pkg, r.pkg != nil && r.err == nil
}

// Package is a script package, loaded lazily: it is located and indexed
// when first imported, and initialized ([Package.EnsureReady]) when a
// member is first used. A bound host package is created already [Ready]
// with its members in Globals.
type Package struct {
	Path     string
	Name     string
	Dir      string
	Standard bool // inside GOROOT (or a bound stdlib stub)

	// the immutable definition: files, index, declaration positions.
	// Bound packages carry a zero image — they have no source — while
	// their execution fields below are populated. Value-embedded (not a
	// pointer) so bound-package guards like `p.Fset != nil` still work.
	PackageImage

	// the per-session execution state: globals, initialization, runtime
	// import refs and the materialization caches. Two sessions built on
	// the same source share nothing here — a session that mutates its
	// globals must not reach another session. Value-embedded (not a
	// pointer) so bound-package literals need no initialization and
	// `p.Globals`-style promoted access keeps working.
	PackageInstance
}

// PackageInstance is everything about a package that is execution
// state rather than definition — the piece [PackageImage] must never
// hold. An instance belongs to one session and must not be shared with
// another session.
type PackageInstance struct {
	Globals *Env // values populated at Initialize / on member access

	// arrayFolds holds this session's folded array lengths: weak
	// *ast.ArrayType -> *arrayFold. A fold's value depends on the
	// session's ambient constants, so it belongs here — never in a
	// shared table, where another version's session could read it. The
	// map dies with the session; node-keyed entries need no cleanup
	// bookkeeping of their own (a node can be GC'd only when nothing
	// references it — the entry is dead weight until then).
	arrayFolds sync.Map

	// HostVars pins package-level vars of a source-built package to host
	// values: the initializer binds the host value instead of evaluating
	// the declared expression. Sentinels like io/fs's ErrNotExist and
	// SkipDir must be the very objects host-bound packages (os,
	// path/filepath) return and compare against. Set by the engine.
	HostVars map[string]Value

	// Scopes maps each parsed file's named import refs by local name.
	Scopes map[*syntax.File]map[string]*ImportRef
	// Imports retains every import in source order, including dot and blank imports.
	Imports map[*syntax.File][]*ImportRef

	// AssetHash is the asset audit's fingerprint of this package's AST
	// and index (see WithAssetAudit); empty when the audit is off so the
	// default path pays no hashing cost.
	AssetHash string

	// Owner is the session that built this package: the engine sets it on
	// source-built packages, and Engine.Call refuses a package another
	// session owns — per-session package state (globals, init results,
	// materialized values) must never cross sessions (M3-1, a dev-time
	// guard rather than a boundary). Nil on host-bound packages, which
	// sessions share on purpose.
	Owner any

	state atomic.Int32 // a State value — member access can come from any goroutine
	// indexed publishes index completion: a goroutine racing a cold
	// load waits on it instead of seeing a half-indexed package.
	// Unmarked on bound host packages, which are born Ready.
	indexed execution.IndexGate

	// initOnce runs the initializer at most once and caches its failure
	// — including panics, which re-panic after being recorded so the
	// once does not leave the package stuck Initializing. initOwner is
	// the goroutine running that once, for cycle re-entry detection, and
	// initCaller the initializer itself, for the packages it needs in turn.
	initOnce    execution.Init
	initCaller  InitCaller
	initOwner   atomic.Int64
	initGid     atomic.Int64 // see SetInitGoroutine
	initStarted atomic.Bool
	// Bootstrap builds and runs the package initializer (var/const decls +
	// init() funcs). Injected by the engine; called exactly once. The run
	// argument executes the __init__ function — supplied by the triggering
	// caller so a spawned goroutine's init runs on ITS VM.
	Bootstrap func(p *Package, run func(*Function) error) error

	// constOnce is the const-only counterpart of initOnce: its panics
	// stay swallowed so the caller can fall back to the full
	// initializer.
	constOnce  execution.Init
	constOwner atomic.Int64
	// ConstBootstrap builds and runs the const-only initializer (const
	// decls, no var specs, no init() funcs) — injected by the engine.
	// A constant binds without the package's side effects; a failure or
	// a nil hook only means callers fall back to the full Bootstrap.
	ConstBootstrap func(p *Package, run func(*Function) error) error

	// RunInit is the default runner used when EnsureReady fires with no
	// explicit VM (host-side callers): the engine installs a fresh-VM
	// runner so init never shares the caller's interpreter state.
	RunInit func(*Function) error

	// LazyInit answers type/signature queries (functions and type decls)
	// without running initializers — set by the engine's InitMode.
	LazyInit bool

	// Specials is the engine's special-form registry (canonical symbol ->
	// handler); the compiler emits OpSpecialCall for calls to these
	// symbols.
	Specials *execution.Registry[SymbolID, SpecialFunc]

	// Types resolves the names of this package's type expressions for
	// [TypeTag]; nil for a package no engine owns.
	Types TypeResolver

	matMu sync.Mutex
	matM  map[IndexedDecl]Value // materialization dedup: one TypeDef/Function identity per decl

	instMu    sync.Mutex
	instM     map[string]instChunk // compiled generic instantiations (InstChunk)
	instCount map[*ast.FuncDecl]int

	inferMu    sync.Mutex
	inferM     map[InstCacheKey]inferEntry // inferred generic instances (Inferred)
	inferCount map[*ast.FuncDecl]int

	specMu    sync.Mutex
	specM     map[SpecKey]*TypeDef // specialized generic typedefs (Specialized)
	specCount map[*ast.TypeSpec]int
}

// MarkIndexed declares that the package is still being indexed: until
// [Package.FinishIndexing], member lookups from other goroutines wait.
// Loaders call it when they create the package.
func MarkIndexed(p *Package) { p.indexed.Mark() }

// FinishIndexing releases the lookups held since [Package.MarkIndexed],
// whether indexing succeeded or failed.
func FinishIndexing(p *Package) { p.indexed.Finish() }

// WaitIndexed blocks until the package has finished indexing (see
// [Package.MarkIndexed]); afterwards Index and the import scopes are
// safe to read from any goroutine.
func WaitIndexed(p *Package) { p.indexed.Wait() }

// IndexReady reports whether indexing finished — the non-blocking form
// of [Package.WaitIndexed]. A package never marked is ready (bound
// packages index at construction).
func IndexReady(p *Package) bool { return p.indexed.Ready() }

// MatCache returns the value built for decl d, calling build when there
// is none yet, so every caller gets the same *TypeDef or *Function for a
// declaration (type identity depends on it). Concurrent callers may both
// run build, but all of them get the first stored result. A failed or nil
// build is not stored.
func MatCache(p *Package, d IndexedDecl, build func(*Package, IndexedDecl) (Value, error)) (Value, error) {
	// build runs outside the lock: it may resolve other decls, which
	// would deadlock on a held lock.
	p.matMu.Lock()
	v, ok := p.matM[d]
	p.matMu.Unlock()
	if ok {
		return v, nil
	}
	v, err := build(p, d)
	if err != nil || v == nil {
		return v, err
	}
	p.matMu.Lock()
	defer p.matMu.Unlock()
	if p.matM == nil {
		p.matM = map[IndexedDecl]Value{}
	}
	if prev, ok := p.matM[d]; ok {
		return prev, nil
	}
	p.matM[d] = v
	return v, nil
}

// Member returns the package member name, initializing the package
// first when the member needs it. Declared functions and types are built
// by materialize, which the engine provides. It reports an error when the
// package failed to initialize or has no such member. Code running on an
// interpreter uses [Package.MemberV] instead.
func Member(p *Package, name string, materialize func(*Package, IndexedDecl) (Value, error)) (Value, error) {
	return MemberV(p, name, materialize, nil)
}

// MemberV is [Package.Member] with an explicit init runner (see
// [Package.EnsureReadyRun]). With a non-nil run, using a var or const
// member initializes the package fully first, as Go guarantees.
func MemberV(p *Package, name string, materialize func(*Package, IndexedDecl) (Value, error), run func(*Function) error) (Value, error) {
	return MemberIn(p, name, materialize, InitCaller{}, run)
}

// MemberIn is [MemberV] for the code by (see [EnsureReadyIn]).
func MemberIn(p *Package, name string, materialize func(*Package, IndexedDecl) (Value, error), by InitCaller, run func(*Function) error) (Value, error) {
	WaitIndexed(p)
	ix := ConcreteIndex(p.Index)
	// A failed initialization must not go unnoticed: globals registered
	// before the failure are partial state, so surface the error instead.
	if p.State() == Failed {
		if err := EnsureReadyIn(p, by, run); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("package %s failed to load", p.Name)
	}
	if v, ok := p.Globals.Get(name); ok {
		// A bound package may serve a function of another package's source
		// ([Deferred]): touching it initializes the package that declares
		// it, as touching a member of that package does.
		if fn, isFn := v.(*Function); isFn && ix == nil && fn.Pkg != nil && !fn.Pkg.LazyInit {
			if err := EnsureReadyIn(fn.Pkg, by, run); err != nil {
				return nil, err
			}
		}
		// A cell bound by the const-only pass reads like an initialized
		// global, but the package never ran its initializers — serving it
		// to running VM code would break Go's guarantee that an imported
		// package is fully initialized before its values serve. In-VM
		// access to a value member completes the init first; host-side
		// callers (run == nil) keep the lazy view they asked for. While
		// the package initializes, its cells and the functions its own
		// code already used are in Globals too: only that initializer may
		// see them, so everyone else waits for it here.
		if st := p.State(); run != nil && ix != nil && st < Ready {
			d, ok := ix.Lookup(name)
			value := ok && (d.Kind == index.ConstDecl || d.Kind == index.VarDecl)
			if value || ok && st == Initializing && d.Kind == index.FuncDecl {
				if err := EnsureReadyIn(p, by, run); err != nil {
					return nil, err
				}
				if fresh, ok := p.Globals.Get(name); ok {
					return fresh, nil
				}
			}
		}
		return v, nil
	}
	if ix != nil && p.LazyInit {
		// functions are queryable without running initializers; var/const
		// values require the package to be Ready
		if d, ok := ix.Lookup(name); ok && d.Kind == index.FuncDecl {
			if materialize == nil {
				return nil, fmt.Errorf("no materializer for %s.%s", p.Name, name)
			}
			return materialize(p, d)
		}
	}
	// A type member is a declaration, not a value: it materializes from
	// the index in either init mode — the package initializes on a value
	// read (a var/const touch or a call), not on a type-only query such
	// as `var t depb.T`.
	if ix != nil {
		if d, ok := ix.Lookup(name); ok && d.Kind == index.TypeDecl {
			if materialize == nil {
				return nil, fmt.Errorf("no materializer for %s.%s", p.Name, name)
			}
			return materialize(p, d)
		}
	}
	// constants need no init — a const member binds through the const-only
	// initializer first. That only holds for host-side lookups (run ==
	// nil, e.g. inspect.Value): inside running VM code a const member is
	// also a signal the caller treats the package as live — crypto/tls's
	// init reads crypto.SHA256 and then calls its .Size(), which touches
	// crypto's vars — so in-VM member access keeps Go's guarantee that an
	// imported package is fully initialized.
	if run == nil && ix != nil {
		if d, ok := ix.Lookup(name); ok && d.Kind == index.ConstDecl {
			if err := EnsureConstsRun(p, run); err == nil {
				if v, ok := p.Globals.Get(name); ok {
					return v, nil
				}
			}
		}
	}
	unbound := func() error {
		return fmt.Errorf("initialization cycle: %s.%s is not bound yet", p.Name, name)
	}
	if p.initializingHere(by.Scope) {
		return nil, unbound()
	}
	if err := EnsureReadyIn(p, by, run); err != nil {
		return nil, err
	}
	if v, ok := p.Globals.Get(name); ok {
		return v, nil
	}
	if p.State() == Initializing {
		// p's initializer waits for this one, so p.name stays unbound.
		return nil, unbound()
	}
	if ix != nil {
		if d, ok := ix.Lookup(name); ok {
			if materialize == nil {
				return nil, fmt.Errorf("no materializer for %s.%s", p.Name, name)
			}
			return materialize(p, d)
		}
	}
	return nil, &UndefinedError{Reason: fmt.Sprintf("undefined: %s.%s", p.Name, name), Candidates: p.memberNameCandidates(name)}
}

// UndefinedError marks a resolution failure as [TrapCodeUndefined] when
// it becomes a trap. It keeps that classification across `%w` wrapping.
// Candidates carries close spellings collected after the failed lookup;
// Reason stays the bare undefined-name message while Error renders the
// human-facing hint.
type UndefinedError struct {
	Reason     string
	Candidates []string
}

func (e *UndefinedError) Error() string { return e.Reason + namesuggest.Suffix(e.Candidates) }

// memberNameCandidates collects close package-member spellings after a
// lookup has already failed. Index reads are declaration metadata only:
// collecting these names does not initialize the package or materialize
// any member. Visibility is caller-dependent — host lookups and go:linkname
// can use unexported members — so the script member path filters the result.
func (p *Package) memberNameCandidates(missing string) []string {
	var c namesuggest.Collector
	if p.Globals != nil {
		c.AddAll(p.Globals.Names())
	}
	if ix := ConcreteIndex(p.Index); ix != nil {
		namesuggest.AddKeys(&c, ix.Funcs)
		namesuggest.AddKeys(&c, ix.Types)
		namesuggest.AddKeys(&c, ix.Consts)
		namesuggest.AddKeys(&c, ix.Vars)
	}
	return c.Candidates(missing, 0)
}

// instChunk is one cached instantiation. It keeps the binds alive, so
// the addresses its key spells cannot be reused by other type values.
type instChunk struct {
	binds map[string]Value
	ch    CompiledChunk
}

// maxInstPerDecl bounds the instantiations cached per generic decl:
// binds rebuilt per call (an anonymous []T inferred from an argument)
// would otherwise retain a chunk per call.
const maxInstPerDecl = 64

// InstKey returns the key under which [Package.SetInstChunk] caches the
// code of a generic instantiation: it identifies the declaration, the
// function name, and the type bound to each type parameter. ok is false
// when a bind is not a *TypeDef.
func InstKey(decl *ast.FuncDecl, file *syntax.File, name string, binds map[string]Value) (string, bool) {
	var b strings.Builder
	writePtr(&b, decl)
	b.WriteByte('|')
	writePtr(&b, file)
	b.WriteByte('|')
	b.WriteString(name)
	if !writeBindsKey(&b, binds, instKeyDepth) {
		return "", false
	}
	return b.String(), true
}

// instKeyDepth bounds how deep writeTypeKey follows nested typedefs
// (Elem, Binds, OuterArgs) before it falls back to the pointer — a
// recursive type would otherwise never end.
const instKeyDepth = 4

func writeBindsKey(b *strings.Builder, binds map[string]Value, depth int) bool {
	names := make([]string, 0, len(binds))
	for k := range binds {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, n := range names {
		b.WriteByte('|')
		b.WriteString(n)
		b.WriteByte('=')
		td, ok := binds[n].(*TypeDef)
		if !ok || td == nil {
			return false
		}
		writeTypeKey(b, td, depth)
	}
	return true
}

// writeTypeKey spells a typedef by what determines it rather than by its
// pointer: call-site inference and re-specialization mint fresh copies
// of one type (a `stringSlice` with the same Spec and Anon, an `[]int`
// from the same type expression), and pointer keys would compile each
// copy again. The spelled parts are the syntax nodes and package/file
// the type resolves in, its name and kind, its local-type scope and
// identity counters, and — recursively — its binds, element and
// display context. Everything else (fields, methods, embeds, caches) is
// derived from those. A bare predeclared basic typedef spells its name
// alone; a host-backed typedef, whose constructor cannot be compared,
// spells its pointer.
func writeTypeKey(b *strings.Builder, td *TypeDef, depth int) {
	if plainBasic(td) {
		b.WriteString(td.Name)
		return
	}
	if depth == 0 || td.HostNew != nil || td.HostScalar != nil {
		b.WriteByte('@')
		writePtr(b, td)
		return
	}
	b.WriteByte('{')
	writePtr(b, td.Pkg)
	b.WriteByte(',')
	writePtr(b, td.File)
	b.WriteByte(',')
	writePtr(b, td.Spec)
	b.WriteByte(',')
	if td.Anon != nil {
		writePtr(b, td.Anon)
	}
	b.WriteByte(',')
	b.WriteString(td.Name)
	b.WriteByte(',')
	b.WriteString(strconv.Itoa(int(td.Kind)))
	b.WriteByte(',')
	writePtr(b, td.LocalTypes)
	b.WriteByte(',')
	b.WriteString(strconv.Itoa(td.Gen))
	if td.Local {
		b.WriteString(",local")
	}
	if td.inInstArgs {
		b.WriteString(",instargs")
	}
	if td.Elem != nil {
		b.WriteString(",elem:")
		writeTypeKey(b, td.Elem, depth-1)
	}
	if len(td.Binds) > 0 && !writeBindsKey(b, td.Binds, depth-1) {
		// a non-typedef bind: fall back to this typedef's identity
		b.WriteString(",@")
		writePtr(b, td)
	}
	for _, list := range [][]Value{td.OuterArgs, td.OuterSpell} {
		b.WriteString(",[")
		for _, v := range list {
			if a, ok := v.(*TypeDef); ok && a != nil {
				writeTypeKey(b, a, depth-1)
			} else {
				fmt.Fprintf(b, "%T:%v", v, v)
			}
			b.WriteByte(';')
		}
		b.WriteByte(']')
	}
	b.WriteByte('}')
}

// AppendTypeKey writes to b a key for td, as [InstKey] does for each
// bind, for callers keying their own caches on types. Distinct copies of
// one typedef produce the same key, except for bound host types.
func AppendTypeKey(b *strings.Builder, td *TypeDef) {
	writeTypeKey(b, td, instKeyDepth)
}

// AppendTypeIDBindsKey writes binds as `|name=TypeID` segments sorted by
// parameter name. keyOf decides whether one typedef has a reusable key;
// ok false means no complete key exists, and nothing is written to b.
func AppendTypeIDBindsKey(b *strings.Builder, binds map[string]Value, keyOf func(*TypeDef) (TypeID, bool)) bool {
	if len(binds) == 0 {
		return true
	}
	type part struct {
		name string
		td   *TypeDef
		tid  TypeID
	}
	parts := make([]part, 0, len(binds))
	for n, v := range binds {
		td, ok := v.(*TypeDef)
		if !ok || td == nil || keyOf == nil {
			return false
		}
		parts = append(parts, part{name: n, td: td})
	}
	slices.SortFunc(parts, func(a, b part) int {
		return strings.Compare(a.name, b.name)
	})
	for i := range parts {
		tid, ok := keyOf(parts[i].td)
		if !ok {
			return false
		}
		parts[i].tid = tid
	}
	for _, p := range parts {
		fmt.Fprintf(b, "|%s=%s", p.name, p.tid)
	}
	return true
}

// InstCacheKey identifies one cached generic instance: the function
// declaration plus the type identities the instance depends on (the
// existing binds and the argument types inference read), spelled as
// TypeID segments joined by the caller — identities, not addresses,
// so separately-minted typedefs of one type share the instance.
type InstCacheKey struct {
	Decl *ast.FuncDecl
	Args string
}

type inferEntry struct {
	fn *Function
}

// maxInferPerDecl bounds the cached inference results per generic decl.
const maxInferPerDecl = 256

// Inferred returns the instance of a generic function that
// [Package.SetInferred] recorded under key.
func Inferred(p *Package, key InstCacheKey) (*Function, bool) {
	p.inferMu.Lock()
	defer p.inferMu.Unlock()
	e, ok := p.inferM[key]
	return e.fn, ok
}

// SetInferred records fn, an instance of the generic function decl
// inferred from argument types, under key. Only a bounded number of
// instances is kept per decl; the rest are silently dropped.
func SetInferred(p *Package, key InstCacheKey, fn *Function) {
	p.inferMu.Lock()
	defer p.inferMu.Unlock()
	if p.inferM == nil {
		p.inferM = map[InstCacheKey]inferEntry{}
		p.inferCount = map[*ast.FuncDecl]int{}
	}
	if _, ok := p.inferM[key]; ok || p.inferCount[key.Decl] >= maxInferPerDecl {
		return
	}
	p.inferCount[key.Decl]++
	p.inferM[key] = inferEntry{fn: fn}
}

// SpecKey identifies one cached specialized typedef: the type's spec
// plus the TypeID spell of its arguments (and the enclosing
// instantiation's args for function-local generics, folded by the
// caller) — a REPL redeclaration mints a new spec, so it keys a new
// specialization.
type SpecKey struct {
	Spec *ast.TypeSpec
	Args string
}

// maxSpecPerSpec bounds the cached specializations per generic spec.
const maxSpecPerSpec = 256

// Specialized returns the typedef [Package.SetSpecialized] recorded
// under key — a generic type already checked and specialized to the
// same arguments.
func Specialized(p *Package, key SpecKey) (*TypeDef, bool) {
	p.specMu.Lock()
	defer p.specMu.Unlock()
	td, ok := p.specM[key]
	return td, ok
}

// SetSpecialized records td, the specialization of the generic type
// spec under key, the way SetInferred records a function instance.
func SetSpecialized(p *Package, key SpecKey, td *TypeDef) {
	p.specMu.Lock()
	defer p.specMu.Unlock()
	if p.specM == nil {
		p.specM = map[SpecKey]*TypeDef{}
		p.specCount = map[*ast.TypeSpec]int{}
	}
	if _, ok := p.specM[key]; ok || p.specCount[key.Spec] >= maxSpecPerSpec {
		return
	}
	p.specCount[key.Spec]++
	p.specM[key] = td
}

// writePtr spells a pointer-shaped value's address (0 for nil).
func writePtr(b *strings.Builder, x any) {
	var p uintptr
	if rv := reflect.ValueOf(x); rv.IsValid() {
		switch rv.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			p = rv.Pointer()
		}
	}
	b.WriteString(strconv.FormatUint(uint64(p), 16))
}

// plainBasic reports whether td is a bare predeclared basic typedef
// (`string`, `int`) carrying nothing but its name and kind. OuterSpell
// is ignored: it only spells function-local type names a typedef's AST
// embeds, and a basic typedef has no AST.
func plainBasic(td *TypeDef) bool {
	canon := BasicTypedef(td.Name)
	if canon == nil || td.Kind != canon.Kind {
		return false
	}
	return td.Pkg == nil && td.File == nil && td.Spec == nil && td.Anon == nil &&
		td.Fields == nil && td.FTags == nil && td.Methods == nil &&
		td.TParams == nil && td.Binds == nil && td.OuterArgs == nil &&
		td.MReqs == nil && td.IEmbeds == nil && td.EmbedSpecs == nil &&
		td.Embeds == nil && td.LocalTypes == nil && td.Elem == nil &&
		td.HostNew == nil && td.HostScalar == nil && !td.Local && td.Gen == 0
}

// InstChunk returns the code compiled earlier for the instantiation key
// from [InstKey]. Instances with the same key can share it.
func InstChunk(p *Package, key string) (CompiledChunk, bool) {
	p.instMu.Lock()
	defer p.instMu.Unlock()
	e, ok := p.instM[key]
	return e.ch, ok
}

// SetInstChunk records the compiled code of an instantiation under key.
// Only a bounded number of instantiations is kept per decl; the rest are
// silently dropped.
func SetInstChunk(p *Package, key string, decl *ast.FuncDecl, binds map[string]Value, ch CompiledChunk) {
	p.instMu.Lock()
	defer p.instMu.Unlock()
	if p.instM == nil {
		p.instM = map[string]instChunk{}
		p.instCount = map[*ast.FuncDecl]int{}
	}
	if _, ok := p.instM[key]; ok || p.instCount[decl] >= maxInstPerDecl {
		return
	}
	p.instCount[decl]++
	p.instM[key] = instChunk{binds: binds, ch: ch}
}

// IndexFuncNames lists the non-init function names declared in ix in
// sorted order. It is the read-only package-index view exposed across the
// public runtime boundary.
func IndexFuncNames(ix PackageIndex) []string {
	x := ConcreteIndex(ix)
	if x == nil {
		return nil
	}
	names := make([]string, 0, len(x.Funcs))
	for name := range x.Funcs {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// LookupIndexedDecl finds a top-level declaration by name in ix.
func LookupIndexedDecl(ix PackageIndex, name string) (IndexedDecl, bool) {
	x := ConcreteIndex(ix)
	if x == nil {
		return nil, false
	}
	return x.Lookup(name)
}

// IndexedDeclFunc returns the function declaration behind d, or nil when
// d is not a function declaration.
func IndexedDeclFunc(d IndexedDecl) *ast.FuncDecl {
	x := ConcreteDecl(d)
	if x == nil {
		return nil
	}
	return x.Func
}
