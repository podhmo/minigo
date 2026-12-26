package integrationtest

import (
	"fmt"
	"go/ast"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/integrationtest/hostsliceview"
	"github.com/podhmo/minigo/internal/runtime"
)

// TestHostSliceView converts and assigns script slices to slice types an
// embedder binds: the script slice sees what host methods and functions
// write. A type binds through HostTypeOf or a plain HostNew.
// Wants come from running testdata/hostsliceview natively.
func TestHostSliceView(t *testing.T) {
	want := []any{
		"[2 4 6] Levels[2 4 6] 12\n[11 5 7] 23 hostsliceview.Levels Levels[11 5 7]\nfail [0 -1 7]\n",
		"Levels[1 0 5] [1 0] [1 0 5]\nLevels[2 0 5] [1 0] 6 3\n18 [3 8] [3 8 7]\n",
		"Levels[9 2] 9 [a! b] Levels[9 2]\nhostsliceview.Levels Levels[9 2] [9 2] hostsliceview.Levels{9, 2}",
		"[a1 [] b2 [t] c3 []] 1 a\n[a!9 [] b!2 [t] c!3 []] 3 a! 3 3\n[a!5 [] c!3 [] b!2 [t]] false\n4 3 d\n[z2 [t] a!5 []]\n",
		"true true true first\ntrue true a\nnew 4 true true 3\n",
		"true true true b;a;\nB B;a;\nhostsliceview.Levels Levels[7] true\ntrue [1] true map[k:1]\n",
		"a!? a!?\n[map[k:2] 0 [b]]\n1 1 2\n2 true w;Levels[7];\n",
		"{a 1 []} &{a 1 []} [{a 1 []} { 0 [t]}] map[k:{a 1 []}]\n{Name:a N:1 Tags:[]} {{a 1 []}} hostsliceview.Item\n",
		"[[c] [A B] [] []] [A B] true\n[[c] [A B] [y] [ x]] 1 [ x] 2\n[A shared] true [[] [A shared] [shared] [ x]]\ntrue 2 2 [A again] [[] [A again] [again] [ x]]\n[0 one two 3] [[two 3] [0 one] [one two]]\n",
		"map[a:2 keep:3 new:5] [map[a:2 keep:3 new:5] map[a:2 keep:3 new:5] map[]]\nmap[a:9 keep:3 new:5] 3\n[3 6] 3\n",
		"true 0 Levels[1 2] Levels[0 0]\nLevels[4 5] 2\n",
		"[[y] []] [y]\n[[p Q] [Q R]] [p Q R]\n[2 8 6] 2 map[a:2]\n[C] [[C] [] [new]] map[a:2] true [[g]] true\n",
	}
	byValue := func(zero any) *runtime.TypeDef {
		return &runtime.TypeDef{Name: fmt.Sprintf("%T", zero), Kind: runtime.KindStruct, HostNew: func() any { return zero }}
	}
	name := &runtime.TypeDef{
		Name: "hostsliceview.Name", Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("string"),
		HostNew: func() any { return hostsliceview.Name("") },
	}
	for _, c := range []struct {
		name    string
		typedef func(zero any) *runtime.TypeDef
	}{
		{"HostTypeOf", minigo.HostTypeOf},
		{"value", byValue},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEngine(t)
			e.Bind("github.com/podhmo/minigo/integrationtest/hostsliceview", map[string]runtime.Value{
				"Levels": c.typedef(hostsliceview.Levels{}),
				"Names":  c.typedef(hostsliceview.Names{}),
				"Name":   name,
				"Total":  &runtime.GoValue{V: hostsliceview.Total},
				"Zero":   &runtime.GoValue{V: hostsliceview.Zero},
				"Kind":   &runtime.GoValue{V: hostsliceview.Kind},
				"Make":   &runtime.GoValue{V: hostsliceview.Make},
				"Item":   minigo.HostTypeOf(hostsliceview.Item{}),
				"Count":  &runtime.GoValue{V: hostsliceview.Count},

				"Owned":     &runtime.GoValue{V: hostsliceview.Owned},
				"Items":     c.typedef(hostsliceview.Items{}),
				"Ptrs":      c.typedef(hostsliceview.Ptrs{}),
				"Stringers": c.typedef(hostsliceview.Stringers{}),
				"Anys":      c.typedef(hostsliceview.Anys{}),
				"Rows":      c.typedef(hostsliceview.Rows{}),
				"Tables":    c.typedef(hostsliceview.Tables{}),
				"Groups":    c.typedef(hostsliceview.Groups{}),
				"Tree":      c.typedef(hostsliceview.Tree{}),
			})
			var got []any
			for _, fn := range []string{"Methods", "Pointer", "Assign", "Structs", "Pointers", "Ifaces", "Shared", "Printed", "Rows", "Maps", "Zero", "Aliases"} {
				got = append(got, run(t, e, "../testdata/hostsliceview", fn))
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("hostsliceview (-want +got):\n%s", diff)
			}
		})
	}
}
