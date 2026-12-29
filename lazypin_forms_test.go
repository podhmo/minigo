package minigo

import (
	"context"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/runtime"
)

const (
	lazySurfacePath  = "github.com/podhmo/minigo/testdata/lazypin/surface"
	lazyFormsPath    = "github.com/podhmo/minigo/testdata/lazypin/forms"
	lazyPkgLevelPath = "github.com/podhmo/minigo/testdata/lazypin/pkglevel"
	lazyBlankMidPath = "github.com/podhmo/minigo/testdata/lazypin/blankmid"
	lazyFailMidPath  = "github.com/podhmo/minigo/testdata/lazypin/failmid"
	lazyFailOncePath = "github.com/podhmo/minigo/testdata/lazypin/failonce"
	lazyCounterPath  = "github.com/podhmo/minigo/testdata/lazypin/counter"
)

// lazyReach is how far a run took a package: not built at all, or built
// and left in a state.
type lazyReach string

const (
	reachAbsent  lazyReach = "absent"
	reachIndexed lazyReach = "indexed"
	reachReady   lazyReach = "ready"
	reachFailed  lazyReach = "failed"
)

func packageReach(t *testing.T, e *Engine, path string) lazyReach {
	t.Helper()
	p, ok := builtPackage(e, path)
	if !ok {
		return reachAbsent
	}
	switch st := p.State(); st {
	case runtime.Indexed:
		return reachIndexed
	case runtime.Ready:
		return reachReady
	case runtime.Failed:
		return reachFailed
	default:
		t.Fatalf("package %s was left in state %v", path, st)
		return ""
	}
}

func requireReach(t *testing.T, e *Engine, path string, want lazyReach) {
	t.Helper()
	if got := packageReach(t, e, path); got != want {
		t.Errorf("package %s is %s, want %s", path, got, want)
	}
}

func requireRunIn(t *testing.T, e *Engine, dir, fn string, want runtime.Value, args ...runtime.Value) {
	t.Helper()
	got, err := e.Run(context.Background(), dir, fn, args...)
	if err != nil {
		t.Fatalf("Run(%s): %v", fn, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Run(%s) mismatch (-want +got):\n%s", fn, diff)
	}
}

func requireRunErrorIn(t *testing.T, e *Engine, dir, fn, want string, args ...runtime.Value) {
	t.Helper()
	_, err := e.Run(context.Background(), dir, fn, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Run(%s): expected error containing %q, got %v", fn, want, err)
	}
}

// TestLazyControlFlowForms pins, for each construct that can keep execution
// away from a mention of another package, that the mention is inert, and
// that taking the other path on the same engine does reach the package.
//
// The default mode asks for some types while compiling the function, which
// indexes the package without running it; strict lazy compile must not even
// do that. If the default mode stops indexing a case, drop its
// normalIndexes.
func TestLazyControlFlowForms(t *testing.T) {
	const dir = "./testdata/lazypin/forms"
	cases := []struct {
		fn            string
		skip, take    runtime.Value
		want          runtime.Value
		normalIndexes bool
		taken         lazyReach
	}{
		{fn: "AndSkips", skip: false, take: true, want: false, normalIndexes: true, taken: reachFailed},
		{fn: "OrSkips", skip: false, take: true, want: true, normalIndexes: true, taken: reachFailed},
		{fn: "SwitchCase", skip: int64(0), take: int64(1), want: int64(1), taken: reachFailed},
		{fn: "SwitchLaterCaseExpr", skip: int64(0), take: int64(1), want: int64(1), normalIndexes: true, taken: reachFailed},
		{fn: "LoopBody", skip: int64(0), take: int64(1), want: int64(1), taken: reachFailed},
		{fn: "RangeBody", skip: int64(0), take: int64(1), want: int64(1), taken: reachFailed},
		{fn: "AfterReturn", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "Closure", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "ClosureArg", skip: false, take: true, want: int64(1), normalIndexes: true, taken: reachFailed},
		{fn: "SelectCase", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "AfterPanic", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "BranchConst", skip: false, take: true, want: int64(1), taken: reachIndexed},
		{fn: "BranchType", skip: false, take: true, want: int64(1), normalIndexes: true, taken: reachIndexed},
		{fn: "BranchLit", skip: false, take: true, want: int64(1), normalIndexes: true, taken: reachFailed},
		{fn: "BranchGeneric", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "BranchGenericInfer", skip: false, take: true, want: int64(1), taken: reachFailed},
		{fn: "BranchInferred", skip: false, take: true, want: int64(1), normalIndexes: true, taken: reachFailed},
		{fn: "BranchArrayLen", skip: false, take: true, want: int64(1), taken: reachIndexed},
		{fn: "BranchAssert", skip: false, take: true, want: int64(1), normalIndexes: true, taken: reachIndexed},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, dir, tc.fn, tc.want, tc.skip)
				want := reachAbsent
				if tc.normalIndexes && mode.name == "normal" {
					want = reachIndexed
				}
				requireReach(t, e, lazySurfacePath, want)

				// Only the reach matters here: AfterPanic recovers.
				_, _ = e.Run(context.Background(), dir, tc.fn, tc.take)
				requireReach(t, e, lazySurfacePath, tc.taken)
			})
		}
	}
}

// TestLazyTypeOnlyForms pins the forms that need no more of another package
// than its type and constant declarations. The initializer of that package panics, so a
// form that starts to initialize it also fails the run.
func TestLazyTypeOnlyForms(t *testing.T) {
	const dir = "./testdata/lazypin/forms"
	cases := []struct {
		fn     string
		want   runtime.Value
		normal lazyReach
		strict lazyReach
	}{
		// The executed code passes by the mention.
		{"TypeSwitchEarlier", int64(1), reachIndexed, reachAbsent},
		{"SigNil", int64(1), reachIndexed, reachAbsent},
		{"SigVariadic", int64(1), reachIndexed, reachAbsent},
		{"FieldOther", int64(1), reachAbsent, reachAbsent},
		{"FieldValueOther", int64(1), reachIndexed, reachIndexed},
		{"MethodSibling", int64(1), reachAbsent, reachAbsent},
		{"MethodSiblingIface", int64(1), reachAbsent, reachAbsent},
		{"EmbeddedPtr", true, reachAbsent, reachAbsent},
		{"Chan", int64(2), reachIndexed, reachAbsent},
		{"NilPtr", true, reachIndexed, reachAbsent},

		// The type itself, or a constant, is needed.
		{"Const", int64(3), reachIndexed, reachIndexed},
		{"ConstExpr", int64(4), reachIndexed, reachIndexed},
		{"LenArr", int64(3), reachIndexed, reachIndexed},
		{"New", int64(0), reachIndexed, reachIndexed},
		{"Lit", int64(5), reachIndexed, reachIndexed},
		{"PtrLit", int64(5), reachIndexed, reachIndexed},
		{"Slice", int64(2), reachIndexed, reachIndexed},
		{"SliceLit", int64(4), reachIndexed, reachIndexed},
		{"Map", int64(1), reachIndexed, reachIndexed},
		{"MapPtr", int64(6), reachIndexed, reachIndexed},
		{"Array", int64(0), reachIndexed, reachIndexed},
		{"NilIface", true, reachIndexed, reachIndexed},
		{"Assert", false, reachIndexed, reachIndexed},
		{"AssertI", false, reachIndexed, reachIndexed},
		{"TypeSwitch", int64(3), reachIndexed, reachIndexed},
		{"GenericVar", int64(0), reachIndexed, reachIndexed},
		{"GenericLit", int64(3), reachIndexed, reachIndexed},
		{"GenericArg", int64(3), reachIndexed, reachIndexed},
		{"LocalGeneric", int64(1), reachIndexed, reachIndexed},
		{"LocalGenericInfer", int64(1), reachIndexed, reachIndexed},
		{"FuncType", true, reachIndexed, reachIndexed},
		{"FuncTypeCall", int64(2), reachIndexed, reachIndexed},
		{"Sizeof", int64(8), reachIndexed, reachIndexed},
		{"Equal", true, reachIndexed, reachIndexed},
		{"ToIface", true, reachIndexed, reachIndexed},
		{"AnyIface", true, reachIndexed, reachIndexed},
		{"Defined", int64(2), reachIndexed, reachIndexed},

		// A method is code, but nothing runs until it is called.
		{"MethodValue", true, reachIndexed, reachIndexed},
		{"MethodExpr", true, reachIndexed, reachIndexed},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, dir, tc.fn, tc.want)
				want := tc.normal
				if mode.name == "strict" {
					want = tc.strict
				}
				requireReach(t, e, lazySurfacePath, want)
			})
		}
	}
}

// TestLazySizeofCall pins that unsafe.Sizeof takes the type of a call from
// the declaration of the callee.
func TestLazySizeofCall(t *testing.T) {
	const dir = "./testdata/lazypin/forms"
	t.Run("normal", func(t *testing.T) {
		e := NewEngine(".")
		requireRunIn(t, e, dir, "SizeofCall", int64(8))
		requireReach(t, e, lazySurfacePath, reachIndexed)
	})
	// Known wrong, see "strict lazy compile initializes a package to size a
	// call or variable of it" in TODO.md: the package is initialized, and
	// since that fails the size is a guess. Expect what normal does once
	// it is fixed.
	t.Run("strict", func(t *testing.T) {
		e := NewEngine(".", WithStrictLazyCompile())
		requireRunIn(t, e, dir, "SizeofCall", int64(16))
		requireReach(t, e, lazySurfacePath, reachFailed)
	})
}

// TestLazyValueForms is the other side of TestLazyTypeOnlyForms: a form that
// uses a value of another package, or calls into it, initializes it first.
// A constant is no such value (see TestLazyConstOnly), but a function that
// reads no package variable is.
func TestLazyValueForms(t *testing.T) {
	const dir = "./testdata/lazypin/forms"
	for _, mode := range lazyModes() {
		for _, fn := range []string{
			"FuncValue", "FuncDiscard", "GenericFunc",
			"MethodCall", "PtrMethodCall", "IfaceCall", "Promoted", "GenericMethod",
			"Addr", "Assign", "Discard", "Defer",
		} {
			t.Run(mode.name+"/"+fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunErrorIn(t, e, dir, fn, "BOOM: surface initialized")
				requireReach(t, e, lazySurfacePath, reachFailed)
			})
		}
	}
}

// TestLazyCompileOnlyCalled pins that taking a function as a value, or
// calling one method of a type, compiles nothing else.
func TestLazyCompileOnlyCalled(t *testing.T) {
	const dir = "./testdata/lazypin/forms"
	for _, mode := range lazyModes() {
		t.Run(mode.name+"/function-value", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "HoldUncalled", true)
			requireReach(t, e, lazyDepAPath, reachReady)
			requireSymbolCompile(t, e, lazyDepAPath, "Uncalled", false)
		})
		for _, fn := range []string{"MethodSibling", "MethodSiblingIface"} {
			t.Run(mode.name+"/"+fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, dir, fn, int64(1))
				requireTypeMethodCompile(t, e, lazyFormsPath, "rcv", "Used", true)
				requireTypeMethodCompile(t, e, lazyFormsPath, "rcv", "Unused", false)
				requireTypeMethodCompile(t, e, lazyFormsPath, "rcv", "Sig", false)
			})
		}
	}
}

// TestLazyDotImport pins that a dot import, whose names carry no package
// qualifier, does not make every unqualified name load the package.
func TestLazyDotImport(t *testing.T) {
	const dir = "./testdata/lazypin/dotuser"
	cases := []struct {
		fn   string
		args []runtime.Value
		want runtime.Value
		boom bool
		dep  lazyReach
	}{
		{fn: "Unrelated", want: int64(1), dep: reachAbsent},
		{fn: "Builtin", want: int64(2), dep: reachAbsent},
		{fn: "DotBranch", args: []runtime.Value{false}, want: int64(1), dep: reachAbsent},
		{fn: "DotBranch", args: []runtime.Value{true}, boom: true, dep: reachFailed},
		{fn: "DotType", want: int64(3), dep: reachIndexed},
		{fn: "DotValue", boom: true, dep: reachFailed},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			name := mode.name + "/" + tc.fn
			if tc.boom {
				name += "-reached"
			}
			t.Run(name, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				if tc.boom {
					requireRunErrorIn(t, e, dir, tc.fn, "BOOM: surface initialized", tc.args...)
				} else {
					requireRunIn(t, e, dir, tc.fn, tc.want, tc.args...)
				}
				requireReach(t, e, lazySurfacePath, tc.dep)
			})
		}
	}
}

// TestLazyPackageLevel pins what the initializer of the entry package
// reaches: the calls in it run even if no function reads their variable,
// but function bodies, types and the imports of a sibling file stay inert.
func TestLazyPackageLevel(t *testing.T) {
	const dir = "./testdata/lazypin/pkglevel"
	for _, mode := range lazyModes() {
		t.Run(mode.name+"/entry-initializer", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "Plain", int64(1))
			requireReach(t, e, lazyDepAPath, reachReady)
			requireReach(t, e, lazySurfacePath, reachIndexed)
			for _, path := range []string{
				lazyDepBPath, lazyDepCPath, lazyBlankMidPath,
				lazyFailMidPath, lazyFailOncePath, lazyCounterPath,
			} {
				requireReach(t, e, path, reachAbsent)
			}
			pkg := requireBuiltPackage(t, e, lazyPkgLevelPath)
			requireImportMaterialization(t, pkg, lazyDepBPath, false)
			requireImportNameNotProbed(t, pkg, lazyDepBPath)

			// started took the first value of the counter in depa.
			requireRunIn(t, e, dir, "DepContinues", int64(12))
		})
		t.Run(mode.name+"/zero-value", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "ReadZero", int64(0))
			requireReach(t, e, lazySurfacePath, reachIndexed)
		})
		t.Run(mode.name+"/func-variable", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "CallTable", int64(1), false)
			requireReach(t, e, lazySurfacePath, reachIndexed)
			requireRunErrorIn(t, e, dir, "CallTable", "BOOM: surface initialized", true)
			requireReach(t, e, lazySurfacePath, reachFailed)
		})
	}
}

// TestLazyDependencyInitializer pins the initializers of a dependency's own
// imports. A type-only use runs none of them, not even for a blank import;
// a call runs them first, and their failure fails the dependency too.
func TestLazyDependencyInitializer(t *testing.T) {
	const dir = "./testdata/lazypin/pkglevel"
	cases := []struct {
		name, typeOnly, call, dep string
	}{
		{"blank-import", "BlankType", "BlankCall", lazyBlankMidPath},
		{"variable", "FailMidType", "FailMidCall", lazyFailMidPath},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, dir, tc.typeOnly, int64(1))
				requireReach(t, e, tc.dep, reachIndexed)
				requireReach(t, e, lazyDepCPath, reachAbsent)

				requireRunErrorIn(t, e, dir, tc.call, "BOOM: depc initialized")
				requireReach(t, e, tc.dep, reachFailed)
				requireReach(t, e, lazyDepCPath, reachFailed)
			})
		}
	}
}

// TestLazyFailedInitializerRunsOnce pins that a failed initializer is not
// tried again: later uses report the same failure.
func TestLazyFailedInitializerRunsOnce(t *testing.T) {
	const dir = "./testdata/lazypin/pkglevel"
	for _, mode := range lazyModes() {
		t.Run(mode.name, func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "FailOnceRecovered", int64(1))
			for range 2 {
				requireRunErrorIn(t, e, dir, "FailOnce", "BOOM: failonce initialized")
			}
			requireRunIn(t, e, dir, "Count", int64(1))
			requireReach(t, e, lazyFailOncePath, reachFailed)
		})
	}
}

// TestLazyBrokenDependency pins that a dependency which cannot be loaded or
// compiled only matters once execution needs it. The sources are written at
// run time because they would break the tools that read testdata.
func TestLazyBrokenDependency(t *testing.T) {
	dir := t.TempDir()
	files := fstest.MapFS{
		"go.mod":      {Data: []byte("module example.com/broken\n\ngo 1.24\n")},
		"syntax/a.go": {Data: []byte("package syntax\n\nfunc Get( int { }\n")},
		"dup/a.go":    {Data: []byte("package dup\n\ntype T struct{ X int }\n\nfunc Get() int { return 1 }\nfunc Get() int { return 2 }\n")},
		"body/a.go":   {Data: []byte("package body\n\nfunc Good() int { return 1 }\nfunc Bad() int { return undefinedName }\n")},
		"main.go": {Data: []byte(`package main

import (
	"example.com/broken/body"
	"example.com/broken/dup"
	"example.com/broken/nowhere"
	"example.com/broken/syntax"
)

func Missing(c bool) int {
	if c {
		return nowhere.Get()
	}
	return 1
}

func MissingType(c bool) int {
	if c {
		var t nowhere.T
		return t.X
	}
	return 1
}

func Syntax(c bool) int {
	if c {
		return syntax.Get()
	}
	return 1
}

func SyntaxType(c bool) int {
	if c {
		var t syntax.T
		return t.X
	}
	return 1
}

func Dup(c bool) int {
	if c {
		return dup.Get()
	}
	return 1
}

func DupLit(c bool) int {
	if c {
		return dup.T{X: 1}.X
	}
	return 1
}

func Body(c bool) int {
	if c {
		return body.Bad()
	}
	return body.Good()
}
`)},
	}
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
	for _, mode := range lazyModes() {
		for _, tc := range []struct{ fn, wantErr string }{
			{"Missing", "nowhere does not exist"},
			{"MissingType", "nowhere does not exist"},
			{"Syntax", "missing ',' in parameter list"},
			{"SyntaxType", "missing ',' in parameter list"},
			{"Dup", "Get redeclared in this block"},
			{"DupLit", "Get redeclared in this block"},
			{"Body", "undefined: undefinedName"},
		} {
			t.Run(mode.name+"/"+tc.fn, func(t *testing.T) {
				e := NewEngine(dir, mode.opts...)
				requireRunIn(t, e, dir, tc.fn, int64(1), false)
				// The failure is remembered, not lost, on a second use.
				for range 2 {
					requireRunErrorIn(t, e, dir, tc.fn, tc.wantErr, true)
				}
				requireRunIn(t, e, dir, tc.fn, int64(1), false)
			})
		}
	}
}
