package mtesting

import (
	"errors"
	"fmt"
	"go/ast"
	"reflect"
	"testing"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// B and F are placeholder host types: `*testing.B` / `*testing.F`
// parameters resolve so the signature scan can report benchmarks and fuzz
// targets as "not supported" instead of failing the build. Nothing ever
// constructs them.
type B struct{}

// F is the fuzz placeholder (see B).
type F struct{}

// M is the argument of TestMain.
type M struct{ queue *Queue }

// ScriptMethod implements [runtime.ScriptMethoder].
func (m *M) ScriptMethod(name string) (func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), bool) {
	if name != "Run" {
		return nil, false
	}
	return func(vc runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
		select {
		case <-m.queue.Ready:
			return nil, errors.New("m.Run: running the tests a second time is not supported")
		default:
		}
		close(m.queue.Ready)
		m.queue.Code = m.queue.runTests(vc)
		return int64(m.queue.Code), nil
	}, true
}

// Run gives the facade the method set of testing.M, which decides the
// interfaces a script may pass it as. Calls reach ScriptMethod instead.
func (m *M) Run() int { panic("testing: M.Run needs the caller of the script") }

// APIType spells the facade as testing.M.
func (m *M) APIType() reflect.Type { return reflect.TypeFor[*testing.M]() }

// testingTB is the bound `testing.TB`: an interface typedef listing
// the methods *T exposes. Go's TB also requires an unexported method
// so callers cannot implement it; the v1 facade has no unexported
// requirement — *T is the only implementation that exists anyway.
var testingTB = &runtime.TypeDef{
	Name: "testing.TB",
	Kind: runtime.KindInterface,
	MReqs: []string{
		"ArtifactDir", "Attr", "Chdir", "Cleanup", "Context", "Deadline",
		"Error", "Errorf", "Fail", "FailNow", "Failed", "Helper",
		"Log", "Logf", "Name", "Output", "Parallel", "Run",
		"Setenv", "Skip", "Skipf", "SkipNow", "Skipped", "TempDir",
	},
}

// internalTest is testing.InternalTest, a struct that holds a test of the
// script, whose *testing.T is td. testify's suite builds one per method.
func internalTest(td *runtime.TypeDef) *runtime.TypeDef {
	return &runtime.TypeDef{
		Name:   "testing.InternalTest",
		Kind:   runtime.KindStruct,
		Fields: []string{"Name", "F"},
		Binds:  map[string]runtime.Value{"T": td},
		Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
			{Names: []*ast.Ident{ast.NewIdent("Name")}, Type: ast.NewIdent("string")},
			{Names: []*ast.Ident{ast.NewIdent("F")}, Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{
				{Type: &ast.StarExpr{X: ast.NewIdent("T")}},
			}}}},
		}}},
	}
}

// Symbols returns the bind map the runner installs as "testing" on its
// dedicated engine: the *testing.T typedef for test signatures,
// testing.M, placeholder B/F/TB typedefs for detection, testing.Short/Verbose,
// and the __run entry the runner calls to run top-level tests.
func Symbols(s *Suite) map[string]runtime.Value {
	testT := stdlib.HostType("testing.T", func() any { return &T{} })
	return map[string]runtime.Value{
		"T":  testT,
		"B":  stdlib.HostType("testing.B", func() any { return &B{} }),
		"F":  stdlib.HostType("testing.F", func() any { return &F{} }),
		"M":  stdlib.HostType("testing.M", func() any { return &M{} }),
		"TB": testingTB,

		"InternalTest": internalTest(testT),
		"Short": &runtime.BuiltinFunc{Name: "testing.Short", Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return s.Short, nil
		}},
		"Testing": &runtime.BuiltinFunc{Name: "testing.Testing", Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return true, nil
		}},
		"CoverMode": &runtime.BuiltinFunc{Name: "testing.CoverMode", Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return "", nil
		}},
		"Verbose": &runtime.BuiltinFunc{Name: "testing.Verbose", Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return s.Verbose, nil
		}},
		// The allocations of the interpreter say nothing about the program's,
		// so none are reported, as runtime.ReadMemStats reports none.
		"AllocsPerRun": &runtime.BuiltinFunc{Name: "testing.AllocsPerRun", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("testing.AllocsPerRun: got %d argument(s), want 2", len(args))
			}
			runs := stdlib.IntOf(hostbridge.GoNative(args[0]))
			for range runs + 1 { // the first one warms up
				if _, err := vc.Call(args[1], nil); err != nil {
					return nil, err
				}
			}
			return float64(0), nil
		}},
		// __run is the runner's entry: it runs the tests of a Queue in one
		// Engine.Call.
		"__run": &runtime.BuiltinFunc{Name: "testing.__run", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("__run: got %d argument(s), want 1", len(args))
			}
			gv, ok := args[0].(*runtime.GoValue)
			if !ok {
				return nil, fmt.Errorf("__run: %T is not a *Queue", args[0])
			}
			q, ok := gv.V.(*Queue)
			if !ok {
				return nil, fmt.Errorf("__run: %T is not a *Queue", gv.V)
			}
			if q.Main != nil {
				return runtime.NIL, q.runMain(vc)
			}
			q.runTests(vc)
			return runtime.NIL, nil
		}},
	}
}
