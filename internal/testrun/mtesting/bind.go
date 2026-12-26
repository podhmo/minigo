package mtesting

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// B, F, M are placeholder host types: `*testing.B` / `*testing.F` /
// `*testing.M` parameters resolve so the signature scan can report
// benchmarks, fuzz targets and TestMain as "not supported" instead of
// failing the build. Nothing ever constructs them.
type B struct{}

// F is the fuzz placeholder (see B).
type F struct{}

// M is the TestMain placeholder (see B).
type M struct{}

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

// Symbols returns the bind map the runner installs as "testing" on its
// dedicated engine: the *testing.T typedef for test signatures,
// placeholder B/F/M/TB typedefs for detection, testing.Short/Verbose,
// and the __run entry the runner calls to run top-level tests.
func Symbols(s *Suite) map[string]runtime.Value {
	return map[string]runtime.Value{
		"T":  stdlib.HostType("testing.T", func() any { return &T{} }),
		"B":  stdlib.HostType("testing.B", func() any { return &B{} }),
		"F":  stdlib.HostType("testing.F", func() any { return &F{} }),
		"M":  stdlib.HostType("testing.M", func() any { return &M{} }),
		"TB": testingTB,
		"Short": &runtime.BuiltinFunc{Name: "testing.Short", Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return s.Short, nil
		}},
		"Verbose": &runtime.BuiltinFunc{Name: "testing.Verbose", Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return s.Verbose, nil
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
			ended := func() bool {
				pc, ok := vc.(runtime.ProcessCaller)
				return ok && pc.ProcessEnded()
			}
			for tt := range q.Tests {
				if ended() {
					break
				}
				tt.Started = true
				tt.run(vc)
				if ended() {
					break // the runner learns why from the Engine.Call
				}
				q.Done <- struct{}{}
			}
			q.Ended = ended()
			return runtime.NIL, nil
		}},
	}
}
