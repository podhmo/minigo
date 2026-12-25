package integrationtest

import (
	"go/ast"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/integrationtest/hostsliceview"
	"github.com/podhmo/minigo/internal/runtime"
)

// TestHostSliceView converts and assigns script slices to slice types an
// embedder binds: the script slice sees what host methods and functions
// write. HostTypeOf spells the type as *T, a plain HostNew as T; both bind.
// Wants come from running testdata/hostsliceview natively.
func TestHostSliceView(t *testing.T) {
	want := []any{
		"[2 4 6] Levels[2 4 6] 12\n[11 5 7] 23 hostsliceview.Levels Levels[11 5 7]\nfail [0 -1 7]\n",
		"Levels[1 0 5] [1 0] [1 0 5]\nLevels[2 0 5] [1 0] 6 3\n18 [3 8] [3 8 7]\n",
		"Levels[9 2] 9 [a! b] Levels[9 2]\nhostsliceview.Levels Levels[9 2] [9 2] hostsliceview.Levels{9, 2}",
	}
	byValue := func(name string, zero any) *runtime.TypeDef {
		return &runtime.TypeDef{Name: name, Kind: runtime.KindStruct, HostNew: func() any { return zero }}
	}
	name := &runtime.TypeDef{
		Name: "hostsliceview.Name", Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("string"),
		HostNew: func() any { return hostsliceview.Name("") },
	}
	for _, c := range []struct {
		name          string
		levels, names *runtime.TypeDef
	}{
		{"HostTypeOf", minigo.HostTypeOf(hostsliceview.Levels{}), minigo.HostTypeOf(hostsliceview.Names{})},
		{"value", byValue("hostsliceview.Levels", hostsliceview.Levels{}), byValue("hostsliceview.Names", hostsliceview.Names{})},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEngine(t)
			e.Bind("github.com/podhmo/minigo/integrationtest/hostsliceview", map[string]runtime.Value{
				"Levels": c.levels,
				"Names":  c.names,
				"Name":   name,
				"Total":  &runtime.GoValue{V: hostsliceview.Total},
				"Zero":   &runtime.GoValue{V: hostsliceview.Zero},
				"Kind":   &runtime.GoValue{V: hostsliceview.Kind},
				"Make":   &runtime.GoValue{V: hostsliceview.Make},
			})
			var got []any
			for _, fn := range []string{"Methods", "Pointer", "Assign"} {
				got = append(got, run(t, e, "../testdata/hostsliceview", fn))
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("hostsliceview (-want +got):\n%s", diff)
			}
		})
	}
}
