//go:generate go run ./internal/cmd/genbind

package minigo

// The lazy-install seam for bound packages: per-path installers
// register into e.pending at engine/session construction (P2-12), and
// the read paths — hostTwin, imports, Bound* queries, the vet check —
// run a path's installer on first use through Install.

import (
	"context"
	"fmt"
	"go/ast"
	"io"
	"os"
	"reflect"
	"sync"

	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	stdatomic "github.com/podhmo/minigo/internal/stdlib/atomic"
	stdlibbase64 "github.com/podhmo/minigo/internal/stdlib/base64"
	stdlibbufio "github.com/podhmo/minigo/internal/stdlib/bufio"
	stdlibbytealg "github.com/podhmo/minigo/internal/stdlib/bytealg"
	stdlibbytes "github.com/podhmo/minigo/internal/stdlib/bytes"
	stdlibcolor "github.com/podhmo/minigo/internal/stdlib/color"
	stdlibcontext "github.com/podhmo/minigo/internal/stdlib/context"
	stdlibcrand "github.com/podhmo/minigo/internal/stdlib/crand"
	stdlibcrc32 "github.com/podhmo/minigo/internal/stdlib/crc32"
	stdlibcsv "github.com/podhmo/minigo/internal/stdlib/csv"
	stdliberrors "github.com/podhmo/minigo/internal/stdlib/errors"
	stdlibfilepath "github.com/podhmo/minigo/internal/stdlib/filepath"
	stdlibflate "github.com/podhmo/minigo/internal/stdlib/flate"
	stdfmt "github.com/podhmo/minigo/internal/stdlib/fmt"
	stdlibgodebug "github.com/podhmo/minigo/internal/stdlib/godebug"
	stdruntime "github.com/podhmo/minigo/internal/stdlib/goruntime"
	stdlibhex "github.com/podhmo/minigo/internal/stdlib/hex"
	stdlibhtml "github.com/podhmo/minigo/internal/stdlib/html"
	stdlibhtmltemplate "github.com/podhmo/minigo/internal/stdlib/htmltemplate"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
	stdjson "github.com/podhmo/minigo/internal/stdlib/json"
	stdlibmaps "github.com/podhmo/minigo/internal/stdlib/maps"
	stdlibmath "github.com/podhmo/minigo/internal/stdlib/math"
	stdlibmd5 "github.com/podhmo/minigo/internal/stdlib/md5"
	stdlibmrand "github.com/podhmo/minigo/internal/stdlib/mrand"
	stdlibnet "github.com/podhmo/minigo/internal/stdlib/net"
	stdlibnetip "github.com/podhmo/minigo/internal/stdlib/netip"
	stdlibos "github.com/podhmo/minigo/internal/stdlib/os"
	stdlibosexec "github.com/podhmo/minigo/internal/stdlib/osexec"
	stdlibpath "github.com/podhmo/minigo/internal/stdlib/path"
	stdlibpng "github.com/podhmo/minigo/internal/stdlib/png"
	stdlibrace "github.com/podhmo/minigo/internal/stdlib/race"
	stdreflect "github.com/podhmo/minigo/internal/stdlib/reflect"
	stdreflectlite "github.com/podhmo/minigo/internal/stdlib/reflectlite"
	stdlibregexp "github.com/podhmo/minigo/internal/stdlib/regexp"
	stdlibsha1 "github.com/podhmo/minigo/internal/stdlib/sha1"
	stdlibsha256 "github.com/podhmo/minigo/internal/stdlib/sha256"
	stdlibsha512 "github.com/podhmo/minigo/internal/stdlib/sha512"
	stdlibslices "github.com/podhmo/minigo/internal/stdlib/slices"
	stdlibsort "github.com/podhmo/minigo/internal/stdlib/sort"
	stdlibstrconv "github.com/podhmo/minigo/internal/stdlib/strconv"
	stdlibstrings "github.com/podhmo/minigo/internal/stdlib/strings"
	stdlibstringslite "github.com/podhmo/minigo/internal/stdlib/stringslite"
	stdlibsync "github.com/podhmo/minigo/internal/stdlib/sync"
	stdlibsyscall "github.com/podhmo/minigo/internal/stdlib/syscall"
	stdlibtestenv "github.com/podhmo/minigo/internal/stdlib/testenv"
	stdlibtexttemplate "github.com/podhmo/minigo/internal/stdlib/texttemplate"
	stdlibtime "github.com/podhmo/minigo/internal/stdlib/time"
	stdlibunicode "github.com/podhmo/minigo/internal/stdlib/unicode"
	stdunsafe "github.com/podhmo/minigo/internal/stdlib/unsafe"
	stdlibutf8 "github.com/podhmo/minigo/internal/stdlib/utf8"
	"github.com/podhmo/minigo/syntax"
)

// registerStdlib registers the per-path installers without running
// them: bound packages build on first use through the install entry.
func (e *Engine) registerStdlib() {
	h := &hostHelpers{env: bindEnv{e}}
	e.pending.Register("fmt", func() { stdfmt.Install(e.bindBound, h, h.ioAdapters(), func() io.Writer { return e.printOut(h) }) })
	e.pending.Register("errors", func() { stdliberrors.Install(e.bindBound, h) })
	e.pending.Register("strings", func() { stdlibstrings.Install(e.bindBound, h, e.td.TypedSeq) })
	e.pending.Register("strconv", func() { stdlibstrconv.Install(e.bindBound) })
	e.pending.Register("bytes", func() { stdlibbytes.Install(e.bindBound) })
	e.pending.Register("unicode", func() { stdlibunicode.Install(e.bindBound) })
	e.pending.Register("unicode/utf8", func() { stdlibutf8.Install(e.bindBound) })
	e.registerStdlibMedia(h)
	e.pending.Register("regexp", func() { stdlibregexp.Install(e.bindBound, h) })
	e.pending.Register("encoding/base64", func() { stdlibbase64.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("encoding/hex", func() { stdlibhex.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("encoding/json", func() {
		stdjson.Install(e.bindBound, h, h.ioAdapters(), stdfmt.ScriptTypeString, stdjson.SourceMembers{
			Member: e.sourceMember("encoding/json"),
			Declare: func(src string, scope map[string]runtime.Value) map[string]*runtime.Function {
				return e.declareMethods("encoding/json", src, scope)
			},
		})
	})
	e.pending.Register("internal/godebug", func() { stdlibgodebug.Install(e.bindBound, h) })
	e.pending.Register("internal/testenv", func() { stdlibtestenv.Install(e.bindBound, h) })
	e.pending.Register("syscall", func() { stdlibsyscall.Install(e.bindBound, h) })
	e.pending.Register("internal/bytealg", func() { stdlibbytealg.Install(e.bindBound, h) })
	e.pending.Register("internal/race", func() { stdlibrace.Install(e.bindBound, h) })
	e.pending.Register("internal/stringslite", func() { stdlibstringslite.Install(e.bindBound, h) })
	e.pending.Register("html", func() { stdlibhtml.Install(e.bindBound) })
	e.pending.Register("path", func() { stdlibpath.Install(e.bindBound) })
	e.pending.Register("reflect", func() { stdreflect.Install(e.bindBound, e.reflectFacade().syms) })
	e.pending.Register("internal/reflectlite", func() { stdreflectlite.Install(e.bindBound, e.reflectHooks()) })
	e.pending.Register("sort", func() { stdlibsort.Install(e.bindBound, h) })
	e.pending.Register("slices", func() { stdlibslices.Install(e.bindBound, h, e.td.TypedSeq) })
	e.pending.Register("maps", func() { stdlibmaps.Install(e.bindBound, h, e.td.TypedSeq) })
	e.pending.Register("os", func() { stdlibos.Install(e.bindBound, h, h.env) })
	e.pending.Register("path/filepath", func() { stdlibfilepath.Install(e.bindBound, h, h.env) })
	e.pending.Register("os/exec", func() { stdlibosexec.Install(e.bindBound, h, h.env) })
	e.registerMinigoBindings(h)
	e.pending.Register("unsafe", func() { stdunsafe.Install(e.bindBound, e.reflectHooks()) })
	e.pending.Register("runtime", func() { stdruntime.Install(e.bindBound, h) })
	e.pending.Register("time", func() { stdlibtime.Install(e.bindBound, h) })
	e.pending.Register("sync", func() { stdlibsync.Install(e.bindBound, h) })
	e.pending.Register("sync/atomic", func() { stdatomic.Install(e.bindBound, h) })
	e.pending.Register("context", func() { stdlibcontext.Install(e.bindBound, h) })
	e.pending.Register("net", func() { stdlibnet.Install(e.bindBound, h, engineFileOf) })
	e.pending.Register("net/netip", func() { stdlibnetip.Install(e.bindBound) })
	e.pending.Register("io", func() { stdio.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("crypto/rand", func() { stdlibcrand.Install(e.bindBound, h, h.ioAdapters(), stdfmt.ScriptTypeString) })
	e.pending.Register("crypto/md5", func() { stdlibmd5.Install(e.bindBound) })
	e.pending.Register("crypto/sha1", func() { stdlibsha1.Install(e.bindBound) })
	e.pending.Register("crypto/sha256", func() { stdlibsha256.Install(e.bindBound) })
	e.pending.Register("crypto/sha512", func() { stdlibsha512.Install(e.bindBound) })
	e.pending.Register("encoding/csv", func() { stdlibcsv.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("bufio", func() { stdlibbufio.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("text/template", func() { stdlibtexttemplate.Install(e.bindBound, h, bindEnv{e}, e.templateFuncMap()) })
	e.pending.Register("html/template", func() { stdlibhtmltemplate.Install(e.bindBound, h, bindEnv{e}, e.templateFuncMap()) })
}

// sourceMember returns a lookup of the functions and types that the Go
// source of a bound package declares, for the members whose binding is
// the source's own.
func (e *Engine) sourceMember(path string) func(name string) (runtime.Value, error) {
	return func(name string) (runtime.Value, error) {
		pkg, err := e.SourceOf(context.Background(), path)
		if err != nil {
			return nil, err
		}
		runtime.WaitIndexed(pkg)
		d, ok := runtime.ConcreteIndex(pkg.Index).Lookup(name)
		if !ok || (d.Kind != index.FuncDecl && d.Kind != index.TypeDecl) {
			return nil, fmt.Errorf("the source of %s declares no function or type %s", path, name)
		}
		return e.materialize(pkg, d)
	}
}

// declareMethods builds the methods that the Go file src declares for a
// bound type of the package path, by name. They run in a package of their
// own whose globals are scope. src is part of the binding, so an error in it
// panics.
func (e *Engine) declareMethods(path, src string, scope map[string]runtime.Value) map[string]*runtime.Function {
	f, err := syntax.ParseFile(e.fset, path+"/minigo_bound.go", []byte(src))
	if err != nil {
		panic(fmt.Sprintf("methods of %s: %v", path, err))
	}
	p := e.newPackage(path, f.AST.Name.Name, "")
	p.Standard = true
	if err := e.indexFiles(p, []*syntax.File{f}, true); err != nil {
		panic(fmt.Sprintf("methods of %s: %v", path, err))
	}
	for name, v := range scope {
		p.Globals.Set(name, v)
	}
	methods := map[string]*runtime.Function{}
	for recv, info := range runtime.ConcreteIndex(p.Index).Types {
		for name, md := range info.Methods {
			methods[name] = e.methodFunc(p, recv, md)
		}
	}
	return methods
}

// reflectFacade is the engine's reflect binding: its symbols and the type
// table behind them.
type reflectFacade struct {
	once sync.Once
	env  *minireflect.Env
	syms map[string]runtime.Value
}

// reflectFacade builds the facade on first use — by the reflect package's
// install, or by an intrinsic that reports a type (json's decode errors).
func (e *Engine) reflectFacade() *reflectFacade {
	f := &e.reflectBind
	f.once.Do(func() { f.env, f.syms = minireflect.New(e.reflectHooks()) })
	return f
}

// reflectTypeValue returns td as the script's reflect.Type value.
func (e *Engine) reflectTypeValue(td *runtime.TypeDef) runtime.Value {
	return e.reflectFacade().env.TypeValue(td)
}

// reflectHooks returns the engine's type machinery in the facade's
// hook shape — the wiring installReflect builds the reflect bind with,
// also used where intrinsics need declared-type layout (unsafe.Offsetof).
func (e *Engine) reflectHooks() minireflect.Hooks {
	return minireflect.Hooks{
		ElemOf:      e.td.ElemOf,
		ResolveType: e.td.ResolveTypeRef,
		FieldTypes:  e.td.FieldTypes,
		TypeMethods: e.td.TypeMethods,
		IfaceReqs:   e.td.IfaceReqs,
		Underlying:  e.td.Underlying,
		AliasOf:     e.td.AliasOf,
		MethodSet:   e.td.ReflectMethodSet,
		TypeAlias:   proxyHostType,
		UnwrapHost:  proxyUnwrapHost,
		HostTwin:    e.hostTwin,
		UnsafePointer: func() *runtime.TypeDef {
			p := e.hostPackageOf("unsafe")
			if p == nil || p.Globals == nil {
				return nil
			}
			v, _ := p.Globals.Get("Pointer")
			td, _ := v.(*runtime.TypeDef)
			return td
		},
		ConstEval: compile.ConstExprValue,
	}
}

// registerStdlibMedia registers numeric, hash and image packages whose
// source implementations bottom out in architecture-specific or compression
// internals unsuitable for interpretation.
func (e *Engine) registerStdlibMedia(h *hostHelpers) {
	e.pending.Register("math", func() { stdlibmath.Install(e.bindBound, h) })
	e.pending.Register("math/rand", func() { stdlibmrand.Install(e.bindBound, bindEnv{e}.MainLang()) })
	e.pending.Register("hash/crc32", func() { stdlibcrc32.Install(e.bindBound) })
	e.pending.Register("compress/flate", func() { stdlibflate.Install(e.bindBound, h, h.ioAdapters()) })
	e.pending.Register("image/color", func() { stdlibcolor.Install(e.bindBound) })
	e.pending.Register("image/png", func() { stdlibpng.Install(e.bindBound) })
}

// hostPackageOf is the typedef lookup's install entry: a registered
// path's install is guaranteed before it is returned; an unregistered
// path only answers the packages already present.
func (e *Engine) hostPackageOf(path string) *runtime.Package {
	e.installBound(path)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pkgs[path]
}

// printOut is where fmt.Print writes: the output of the engine, or the file
// that the script assigned to os.Stdout.
func (e *Engine) printOut(h *hostHelpers) io.Writer {
	engineOut := h.out()
	e.mu.Lock()
	p := e.pkgs["os"]
	e.mu.Unlock()
	if p == nil {
		return engineOut
	}
	v, ok := p.Globals.Get("Stdout")
	if !ok {
		return engineOut
	}
	if c, ok := v.(*runtime.Cell); ok {
		v = c.Elem
	}
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.GoValue:
		if _, initial := x.V.(*stdlibos.EngineStdout); initial {
			return engineOut
		}
		if w, ok := x.V.(io.Writer); ok {
			return w
		}
	case nil, runtime.Nil, *runtime.TypedNil:
		return (*os.File)(nil) // whose Write returns os.ErrInvalid
	}
	return engineOut
}

// installBound installs a registered path's bound package on first use.
// A source-built package already in e.pkgs keeps answering loads: the
// bound table still installs into names, but preservePkgs keeps the
// installer's Bind from touching e.pkgs — no overwrite, no restore
// window, so a concurrent Bind can never be clobbered.
func (e *Engine) installBound(path string) {
	e.mu.Lock()
	_, occupied := e.pkgs[path]
	if occupied && e.names.Bound(path) {
		occupied = false // pkgs already holds a bound package
	}
	if occupied {
		if e.preservePkgs == nil {
			e.preservePkgs = map[string]bool{}
		}
		e.preservePkgs[path] = true
	}
	e.mu.Unlock()
	if occupied {
		defer func() {
			e.mu.Lock()
			delete(e.preservePkgs, path)
			e.mu.Unlock()
		}()
	}
	e.pending.Install(path)
}

// bindBound is [Engine.Bind] for the lazy installers: a path already
// bound — an explicit Bind, or a sibling alias installed on first use
// — is not clobbered by the default table. The publish-time check and
// the publish share one critical section, so an explicit Bind landing
// while the table was still building also wins.
func (e *Engine) bindBound(importPath string, symbols map[string]runtime.Value) {
	e.mu.Lock()
	bound := e.names.Bound(importPath)
	e.mu.Unlock()
	if bound {
		return
	}
	p := e.bindTable(importPath, symbols)
	e.mu.Lock()
	if e.names.Bound(importPath) {
		e.mu.Unlock()
		return
	}
	tdKeys, seq := e.bindPublishLocked(importPath, p)
	e.mu.Unlock()
	e.bindInternTypedefs(p, tdKeys, seq)
}

// registered reports whether path is bound — installed already or
// registered for lazy install.
func (e *Engine) registered(path string) bool {
	return e.names.Bound(path) || e.pending.Registered(path)
}

// templateFuncMap returns this session's FuncMap typedef — one per
// registry so td.Pkg names the session's own bound package instead of
// leaking the first engine's across all of them (P2-12).
func (e *Engine) templateFuncMap() *runtime.TypeDef {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sessionState.templateFuncMap == nil {
		e.sessionState.templateFuncMap = &runtime.TypeDef{Name: "text/template.FuncMap", Kind: runtime.KindMap,
			Anon: &ast.MapType{Key: ast.NewIdent("string"), Value: ast.NewIdent("any")}}
	}
	return e.sessionState.templateFuncMap
}

// hostSymbol converts a plain Go value in a [Engine.Bind] symbol map to its
// script form; runtime values pass through unchanged.
func hostSymbol(name string, v runtime.Value) runtime.Value {
	switch v.(type) {
	case *runtime.BuiltinFunc, *runtime.TypeDef, *runtime.GoValue, int64, float64, string, bool:
		return v // the common cases, without reflect
	case nil:
		return runtime.NIL
	}
	t := reflect.TypeOf(v)
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	if base.PkgPath() == runtimePkgPath {
		return v
	}
	if t.Kind() == reflect.Func {
		return WrapFunc(name, v)
	}
	if t.Name() != "" && t.PkgPath() != "" && (t.Kind() <= reflect.Complex128 || t.Kind() == reflect.String) {
		return v // named host scalars (time.Duration) are script values as is
	}
	return ValueOf(v)
}
