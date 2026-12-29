package vm

import (
	"errors"
	"go/ast"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

var errTestResolve = errors.New("test resolve failure")

func declaredResultCacheFunc(pkg *runtime.Package) *runtime.Function {
	return &runtime.Function{
		Pkg: pkg,
		Decl: &ast.FuncDecl{Type: &ast.FuncType{
			Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("int")}}},
		}},
	}
}

func TestDeclaredResultCachesResolution(t *testing.T) {
	pkg := &runtime.Package{Path: "example.com/p", Name: "p"}
	pkg.Globals = runtime.NewEnv()
	fn := declaredResultCacheFunc(pkg)
	want := runtime.BasicTypedef("int")
	calls := 0
	v := &VM{H: Hooks{ResolveType: func(*runtime.TypeDef, ast.Expr) (*runtime.TypeDef, error) {
		calls++
		return want, nil
	}}}

	if got := v.declaredResult(fn, 0); got != want {
		t.Fatalf("first declaredResult = %#v, want %#v", got, want)
	}
	if got := v.declaredResult(fn, 0); got != want {
		t.Fatalf("second declaredResult = %#v, want %#v", got, want)
	}
	if calls != 1 {
		t.Fatalf("ResolveType calls = %d, want 1", calls)
	}

	pkg.Globals.Touch()
	if got := v.declaredResult(fn, 0); got != want {
		t.Fatalf("declaredResult after package mutation = %#v, want %#v", got, want)
	}
	if calls != 2 {
		t.Fatalf("ResolveType calls after package mutation = %d, want 2", calls)
	}

	runtime.MethodSetsChanged()
	if got := v.declaredResult(fn, 0); got != want {
		t.Fatalf("declaredResult after method metadata mutation = %#v, want %#v", got, want)
	}
	if calls != 3 {
		t.Fatalf("ResolveType calls after method metadata mutation = %d, want 3", calls)
	}

	inst := runtime.WithBinds(fn, map[string]runtime.Value{"T": runtime.BasicTypedef("string")})
	if got := v.declaredResult(inst, 0); got != want {
		t.Fatalf("instantiated declaredResult = %#v, want %#v", got, want)
	}
	if calls != 4 {
		t.Fatalf("ResolveType calls after instantiation = %d, want 4", calls)
	}
}

func TestDeclaredResultDoesNotCacheResolutionError(t *testing.T) {
	pkg := &runtime.Package{Path: "example.com/p", Name: "p"}
	pkg.Globals = runtime.NewEnv()
	fn := declaredResultCacheFunc(pkg)
	want := runtime.BasicTypedef("int")
	fail := true
	calls := 0
	v := &VM{H: Hooks{ResolveType: func(*runtime.TypeDef, ast.Expr) (*runtime.TypeDef, error) {
		calls++
		if fail {
			return nil, errTestResolve
		}
		return want, nil
	}}}

	if got := v.declaredResult(fn, 0); got != nil {
		t.Fatalf("failed declaredResult = %#v, want nil", got)
	}
	fail = false
	if got := v.declaredResult(fn, 0); got != want {
		t.Fatalf("declaredResult after transient failure = %#v, want %#v", got, want)
	}
	if calls != 2 {
		t.Fatalf("ResolveType calls = %d, want 2", calls)
	}
}

func TestDeclaredResultSlotsResolveIndependently(t *testing.T) {
	pkg := &runtime.Package{Path: "example.com/p", Name: "p"}
	pkg.Globals = runtime.NewEnv()
	fn := &runtime.Function{
		Pkg: pkg,
		Decl: &ast.FuncDecl{Type: &ast.FuncType{
			Results: &ast.FieldList{List: []*ast.Field{
				{Names: []*ast.Ident{ast.NewIdent("a"), ast.NewIdent("b")}, Type: ast.NewIdent("int")},
				{Names: []*ast.Ident{ast.NewIdent("c")}, Type: ast.NewIdent("string")},
			}},
		}},
	}
	calls := 0
	v := &VM{H: Hooks{ResolveType: func(_ *runtime.TypeDef, expr ast.Expr) (*runtime.TypeDef, error) {
		calls++
		return runtime.BasicTypedef(expr.(*ast.Ident).Name), nil
	}}}

	wantTypes := []string{"string", "int", "int", "string"}
	for i, resultIndex := range []int{2, 0, 1, 2} {
		got := v.declaredResult(fn, resultIndex)
		if got == nil || got.Name != wantTypes[i] {
			t.Fatalf("declaredResult(fn, %d) = %#v, want %s", resultIndex, got, wantTypes[i])
		}
	}
	if calls != 3 {
		t.Fatalf("ResolveType calls = %d, want 3", calls)
	}
}
