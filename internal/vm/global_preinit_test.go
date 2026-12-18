package vm

import (
	"go/ast"
	"go/token"
	"testing"
	"time"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

func preinitTestPackage(t *testing.T, src string) (*runtime.Package, *index.Decl, *syntax.File) {
	t.Helper()
	fset := token.NewFileSet()
	sf, err := syntax.ParseFile(fset, "p.go", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	ix, err := index.Build([]*syntax.File{sf})
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	p := &runtime.Package{
		PackageImage:    runtime.PackageImage{Index: ix},
		PackageInstance: runtime.PackageInstance{Globals: runtime.NewEnv()},
	}
	return p, ix.Vars["later"], sf
}

func TestPreinitGlobalLazyTypeResolution(t *testing.T) {
	p, d, sf := preinitTestPackage(t, "package p\nvar later int\n")
	calls := 0
	v := &VM{}
	v.H.DeferredType = func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error) {
		calls++
		id, _ := site.Expr.(*ast.Ident)
		if id == nil || id.Name != "int" {
			t.Fatalf("DeferredType expr = %#v, want int", site.Expr)
		}
		return runtime.BasicTypedef("int"), nil
	}
	f := &frame{v: v, fn: &runtime.Function{Pkg: p, File: sf}}

	first := v.preinitGlobal(p, d)
	second, ok := v.globalRef(f, "later")
	if !ok {
		t.Fatal("second address lookup did not resolve")
	}
	if first != second {
		t.Fatalf("address lookups used different cells: %p vs %p", first, second)
	}
	if calls != 0 {
		t.Fatalf("address-only lookups resolved the type %d times, want 0", calls)
	}

	got, _, _, err := v.resolveGlobalKind(f, "later")
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if got != int64(0) {
		t.Fatalf("first read = %#v, want int64(0)", got)
	}
	if calls != 1 {
		t.Fatalf("first read resolved the type %d times, want 1", calls)
	}
	got, _, _, err = v.resolveGlobalKind(f, "later")
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got != int64(0) {
		t.Fatalf("second read = %#v, want int64(0)", got)
	}
	if calls != 1 {
		t.Fatalf("second read resolved the type %d times, want 1", calls)
	}
}

func TestPreinitGlobalDeclarationPreparesUnreadZero(t *testing.T) {
	p, d, sf := preinitTestPackage(t, "package p\nvar later int\n")
	v := &VM{}
	v.H.DeferredType = func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error) {
		return runtime.BasicTypedef("int"), nil
	}
	f := &frame{v: v, fn: &runtime.Function{Pkg: p, File: sf}}
	cell := v.preinitGlobal(p, d)

	v.bindGlobal(f, "later", runtime.NIL, bytecode.NewGlobalNoInit)
	got, ok := runtime.Deref(cell)
	if !ok {
		t.Fatal("cell did not deref")
	}
	if got != int64(0) {
		t.Fatalf("*p after var declaration = %#v, want int64(0)", got)
	}
	if cell.Lazy.Pending() {
		t.Fatal("lazy type information survived declaration execution")
	}
}

func TestPreinitGlobalNoInitPreservesValueWrittenBeforeTypeResolution(t *testing.T) {
	p, d, sf := preinitTestPackage(t, "package p\nvar later int\n")
	v := &VM{}
	v.H.DeferredType = func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error) {
		return runtime.BasicTypedef("int"), nil
	}
	f := &frame{v: v, fn: &runtime.Function{Pkg: p, File: sf}}
	cell := v.preinitGlobal(p, d)

	if ok := runtime.SetRef(cell, int64(7)); !ok {
		t.Fatal("SetRef failed")
	}
	v.bindGlobal(f, "later", runtime.NIL, bytecode.NewGlobalNoInit)
	got, ok := runtime.Deref(cell)
	if !ok {
		t.Fatal("cell did not deref")
	}
	if got != int64(7) {
		t.Fatalf("*p after var declaration = %#v, want int64(7)", got)
	}
}

func TestPreinitGlobalInfersSingleResultFunctionType(t *testing.T) {
	p, d, _ := preinitTestPackage(t, "package p\nvar later = makeInt()\nfunc makeInt() int { return 42 }\n")
	v := &VM{}
	calls := 0
	v.H.DeferredType = func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error) {
		calls++
		if _, ok := site.Expr.(*ast.Ident); !ok {
			t.Fatalf("inferred result type expression = %T, want *ast.Ident", site.Expr)
		}
		return runtime.BasicTypedef("int"), nil
	}
	cell := v.preinitGlobal(p, d)
	if calls != 0 {
		t.Fatalf("type hook calls after address-only cell creation = %d, want 0", calls)
	}
	got, ok := runtime.Deref(cell)
	if !ok {
		t.Fatal("cell did not deref")
	}
	if got != int64(0) {
		t.Fatalf("lazy zero = %#v, want int64(0)", got)
	}
	if calls != 1 {
		t.Fatalf("type hook calls = %d, want 1", calls)
	}
}

func TestPreinitGlobalInferredCallTypeUsesCalleeFile(t *testing.T) {
	fset := token.NewFileSet()
	varFile, err := syntax.ParseFile(fset, "vars.go", []byte("package p\nvar later = makeInt()\n"))
	if err != nil {
		t.Fatalf("parse vars: %v", err)
	}
	funcFile, err := syntax.ParseFile(fset, "funcs.go", []byte("package p\ntype number int\nfunc makeInt() number { return 42 }\n"))
	if err != nil {
		t.Fatalf("parse funcs: %v", err)
	}
	ix, err := index.Build([]*syntax.File{varFile, funcFile})
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	p := &runtime.Package{
		PackageImage:    runtime.PackageImage{Index: ix},
		PackageInstance: runtime.PackageInstance{Globals: runtime.NewEnv()},
	}
	v := &VM{}
	v.H.DeferredType = func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error) {
		if site.File != funcFile {
			t.Fatalf("inferred result type file = %v, want funcs.go", site.File)
		}
		return runtime.BasicTypedef("int"), nil
	}
	cell := v.preinitGlobal(p, ix.Vars["later"])
	runtime.Deref(cell)
}

func TestLazyCellPrepareReentryDoesNotDeadlock(t *testing.T) {
	state := &runtime.CellLazyState{CurrentGoroutine: goroutineID}
	cell := &runtime.Cell{Elem: runtime.NIL, Lazy: state}
	var inner runtime.Value
	state.PrepareHook = func(c *runtime.Cell) {
		inner = c.Value()
		state.Publish(c, runtime.BasicTypedef("int"), int64(0))
	}
	done := make(chan struct{})
	go func() {
		cell.Value()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reentrant lazy preparation deadlocked")
	}
	if inner != runtime.NIL {
		t.Fatalf("reentrant read = %#v, want the unpublished placeholder", inner)
	}
	if got := cell.Value(); got != int64(0) {
		t.Fatalf("prepared value = %#v, want int64(0)", got)
	}
}

func TestLazyCellPrepareBlocksForeignReader(t *testing.T) {
	idCalls := make(chan struct{}, 4)
	state := &runtime.CellLazyState{CurrentGoroutine: func() int64 {
		idCalls <- struct{}{}
		return goroutineID()
	}}
	cell := &runtime.Cell{Elem: runtime.NIL, Lazy: state}
	started := make(chan struct{})
	release := make(chan struct{})
	state.PrepareHook = func(c *runtime.Cell) {
		close(started)
		<-release
		state.Publish(c, runtime.BasicTypedef("int"), int64(0))
	}
	go func() { cell.Value() }()
	<-idCalls
	<-started

	second := make(chan runtime.Value, 1)
	go func() { second <- cell.Value() }()
	<-idCalls
	select {
	case got := <-second:
		t.Fatalf("foreign reader completed before preparation with %#v", got)
	default:
	}
	close(release)
	select {
	case got := <-second:
		if got != int64(0) {
			t.Fatalf("foreign reader = %#v, want int64(0)", got)
		}
	case <-time.After(time.Second):
		t.Fatal("foreign reader stayed blocked after preparation")
	}
}
