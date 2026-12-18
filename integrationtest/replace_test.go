package integrationtest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/runtime"
)

func TestReplaceSourceFuncScriptReplacement(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	fake := fakeLoadUser(t, e)
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadUser", fake); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/main", "Render")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("fake/fake", got); diff != "" {
		t.Fatalf("Render() mismatch (-want +got):\n%s", diff)
	}
	got, err = e.Run(ctx, "../testdata/srcreplace/main", "Direct")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("fake", got); diff != "" {
		t.Fatalf("Direct() mismatch (-want +got):\n%s", diff)
	}

	s := e.NewSession()
	got, err = s.Run(ctx, "../testdata/srcreplace/main", "Render")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("fake/fake", got); diff != "" {
		t.Fatalf("session Render() mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncGoReplacement(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	replacement := func(id int) (int, error) { return 42, nil }
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadScore", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "Score")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(int64(42), got); diff != "" {
		t.Fatalf("Score() mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncAfterMemberReadSamePackage(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	replacement, err := e.Member(ctx, "../testdata/srcreplace/app", "LoadUser")
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := e.Package(ctx, "../testdata/srcreplace/app")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(runtime.Indexed, pkg.State()); diff != "" {
		t.Fatalf("package state after Member mismatch (-want +got):\n%s", diff)
	}
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadUser", replacement); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceSourceFuncScriptReplacementInitializesTargetPackage(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	fake := fakeLoadUser(t, e)
	pkg := replaceAndPackage(t, e, "LoadUser", fake)
	if _, err := e.Call(ctx, pkg, "LoadUser", int64(3)); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(runtime.Ready, pkg.State()); diff != "" {
		t.Fatalf("package state mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncScriptReplacementSessionStateIsolated(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	fake := fakeLoadUser(t, e)
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadUser", fake); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s := e.NewSession()
		got, err := s.Run(ctx, "../testdata/srcreplace/main", "Direct")
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff("fake", got); diff != "" {
			t.Fatalf("session %d Direct() mismatch (-want +got):\n%s", i, diff)
		}
		fakePkg, err := s.Package(ctx, "../testdata/srcreplace/fake")
		if err != nil {
			t.Fatal(err)
		}
		calls, err := s.Call(ctx, fakePkg, "Calls")
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(int64(1), calls); diff != "" {
			t.Fatalf("session %d Calls() mismatch (-want +got):\n%s", i, diff)
		}
	}
}

func TestReplaceSourceFuncGoReplacementInitializesTargetPackage(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	replacement := func(id int) (int, error) { return 42, nil }
	pkg := replaceAndPackage(t, e, "LoadScore", replacement)
	if _, err := e.Call(ctx, pkg, "LoadScore", int64(3)); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(runtime.Ready, pkg.State()); diff != "" {
		t.Fatalf("package state mismatch (-want +got):\n%s", diff)
	}
	got, err := e.Call(ctx, pkg, "InitScore")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(int64(42), got); diff != "" {
		t.Fatalf("InitScore() mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncGoReplacementAnyRoundTrip(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	var seen any
	replacement := func(v any) any {
		seen = v
		return v
	}
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "PassUser", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "RoundTrip")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("roundtrip", got); diff != "" {
		t.Fatalf("RoundTrip() mismatch (-want +got):\n%s", diff)
	}
	if s, ok := seen.(string); ok {
		t.Fatalf("Go replacement received display string %q instead of a pass-through value", s)
	}
}

func TestReplaceSourceFuncGoReplacementAnyPointerRoundTrip(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	replacement := func(v any) any { return v }
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "PassUserPtr", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "RoundTripPtr")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("ptr", got); diff != "" {
		t.Fatalf("RoundTripPtr() mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncGoReplacementNilError(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	var seen any
	replacement := func(v any) any {
		seen = v
		return v
	}
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "PassAny", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "NilErrorRoundTrip")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(true, got); diff != "" {
		t.Fatalf("NilErrorRoundTrip() mismatch (-want +got):\n%s", diff)
	}
	if seen != nil {
		t.Fatalf("Go replacement received %#v for a nil error interface, want nil", seen)
	}
}

func TestReplaceSourceFuncGoReplacementAnyIntRoundTrip(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	var seen any
	replacement := func(v any) any { seen = v; return v }
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "PassAny", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "IntRoundTrip")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(true, got); diff != "" {
		t.Fatalf("IntRoundTrip() mismatch (-want +got):\n%s", diff)
	}
	if _, ok := seen.(int); !ok {
		t.Fatalf("Go replacement received %T for a script int, want int", seen)
	}

	seen = nil
	got, err = e.Run(ctx, "../testdata/srcreplace/app", "Int64RoundTrip")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(true, got); diff != "" {
		t.Fatalf("Int64RoundTrip() mismatch (-want +got):\n%s", diff)
	}
	if _, ok := seen.(int64); !ok {
		t.Fatalf("Go replacement received %T for a script int64, want int64", seen)
	}
}

func TestReplaceSourceFuncTargetOnlyBuiltinKeepsErrorResult(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	target := func(id int) (int, error) { return 0, errors.New("fake failure") }
	replacement := &runtime.BuiltinFunc{Name: "fakeLoadScore", Target: target}
	if err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadScore", replacement); err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, "../testdata/srcreplace/app", "Score")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(int64(-1), got); diff != "" {
		t.Fatalf("Score() mismatch (-want +got):\n%s", diff)
	}
}

func fakeLoadUser(t *testing.T, e *minigo.Engine) runtime.Value {
	t.Helper()
	fake, err := e.Member(context.Background(), "../testdata/srcreplace/fake", "LoadUser")
	if err != nil {
		t.Fatal(err)
	}
	return fake
}

func replaceAndPackage(t *testing.T, e *minigo.Engine, name string, replacement any) *runtime.Package {
	t.Helper()
	if err := e.ReplaceSourceFunc(context.Background(), "../testdata/srcreplace/app", name, replacement); err != nil {
		t.Fatal(err)
	}
	pkg, err := e.Package(context.Background(), "../testdata/srcreplace/app")
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestReplaceSourceFuncRefreshAfterSignatureEdit(t *testing.T) {
	ctx := context.Background()
	e := setupEditedReplacement(t, registerIntLoadReplacement)
	s := e.NewSession()
	if err := s.ReplaceSourceFunc(ctx, replacementEditAppPath, "Load", func(string) int { return 42 }); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(ctx, replacementEditAppPath, "Use")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(int64(42), got); diff != "" {
		t.Fatalf("Use() mismatch (-want +got):\n%s", diff)
	}
}

func TestReplaceSourceFuncStaleReplacementErrorsOnCall(t *testing.T) {
	e := setupEditedReplacement(t, registerIntLoadReplacement)
	requireStaleReplacement(t, e.NewSession())
}

func TestReplaceSourceFuncScriptStaleReplacementErrorsOnCall(t *testing.T) {
	e := setupEditedReplacement(t, registerScriptLoadReplacement)
	requireStaleReplacement(t, e.NewSession())
}

func TestReplaceSourceFuncMissingSamePackageReloadErrorsOnCall(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeModule(t, root, map[string]string{
		"go.mod": "module example.com/replaceedit\n\ngo 1.23\n",
		"app/app.go": `package app

func Load(id int) int { return id }
func LoadFake(id int) int { return 2 }
func Use() int { return Load(7) }
`,
	})
	e := minigo.NewEngine(root)
	fake, err := e.Member(ctx, replacementEditAppPath, "LoadFake")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ReplaceSourceFunc(ctx, replacementEditAppPath, "Load", fake); err != nil {
		t.Fatal(err)
	}
	writeModule(t, root, map[string]string{
		"app/app.go": `package app

func Load(id int) int { return id }
func Use() int { return Load(7) }
`,
	})
	requireStaleReplacement(t, e.NewSession())
}

const replacementEditAppPath = "example.com/replaceedit/app"

func setupEditedReplacement(t *testing.T, register func(*minigo.Engine) error) *minigo.Engine {
	t.Helper()
	root := writeReplacementEditModule(t)
	e := minigo.NewEngine(root)
	if err := register(e); err != nil {
		t.Fatal(err)
	}
	writeReplacementEditApp(t, root, `package app

func Load(id string) int { return len(id) }
func Use() int { return Load("x") }
`)
	return e
}

func registerIntLoadReplacement(e *minigo.Engine) error {
	return e.ReplaceSourceFunc(context.Background(), replacementEditAppPath, "Load", func(int) int { return 2 })
}

func registerScriptLoadReplacement(e *minigo.Engine) error {
	ctx := context.Background()
	fake, err := e.Member(ctx, "example.com/replaceedit/fake", "Load")
	if err != nil {
		return err
	}
	return e.ReplaceSourceFunc(ctx, replacementEditAppPath, "Load", fake)
}

func requireStaleReplacement(t *testing.T, e *minigo.Engine) {
	t.Helper()
	_, err := e.Run(context.Background(), replacementEditAppPath, "Use")
	if err == nil || !strings.Contains(err.Error(), "stale source replacement") {
		t.Fatalf("want stale replacement error, got %v", err)
	}
}

func writeReplacementEditModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeModule(t, root, map[string]string{
		"go.mod":       "module example.com/replaceedit\n\ngo 1.23\n",
		"app/app.go":   "package app\n\nfunc Load(id int) int { return id }\nfunc Use() int { return Load(1) }\n",
		"fake/fake.go": "package fake\n\nfunc Load(id int) int { return 2 }\n",
	})
	return root
}

func writeReplacementEditApp(t *testing.T, root, source string) {
	t.Helper()
	writeModule(t, root, map[string]string{"app/app.go": source})
}

func TestReplaceSourceFuncRejectsCapturedClosure(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	fake := fakeLoadUser(t, e)
	fn, ok := runtime.Unwrap(fake).(*runtime.Function)
	if !ok {
		t.Fatalf("LoadUser is %T, want *runtime.Function", fake)
	}
	closure := &runtime.Closure{Fn: fn, Upvals: []*runtime.Cell{{Elem: int64(1)}}}
	err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadUser", closure)
	if err == nil || !strings.Contains(err.Error(), "captured variables") {
		t.Fatalf("want captured closure error, got %v", err)
	}
}

func TestReplaceSourceFuncRejectsBadSignature(t *testing.T) {
	e := minigo.NewEngine("..")
	err := e.ReplaceSourceFunc(context.Background(), "../testdata/srcreplace/app", "LoadScore", func(string) int { return 0 })
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("want signature error, got %v", err)
	}
}

func TestReplaceSourceFuncRejectsAfterInitialization(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("..")
	if _, err := e.Run(ctx, "../testdata/srcreplace/app", "Render"); err != nil {
		t.Fatal(err)
	}
	err := e.ReplaceSourceFunc(ctx, "../testdata/srcreplace/app", "LoadUser", func(int) any { return nil })
	if err == nil || !strings.Contains(err.Error(), "already initializing") {
		t.Fatalf("want initialization error, got %v", err)
	}
}
