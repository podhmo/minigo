package integrationtest

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/runtime"
)

// What a host function stores in a map of the script replaces the old value:
// it neither writes into the container that was there nor keeps its type.
func TestHostReplacesMapValues(t *testing.T) {
	const src = `package main

import (
	"fmt"

	"example.com/host"
)

type U8 uint8

func Run() string {
	row, list := []int{1, 2}, []any{1, "a"}
	typed, inner := map[string]int{"a": 1}, map[string]any{"a": 1}
	nested := []any{row, inner}
	m := map[string]any{"row": row, "list": list, "typed": typed, "inner": inner, "nested": nested}
	host.Replace(m)
	s := fmt.Sprintln(row, list, typed, inner, nested, m)
	m = map[string]any{"row": row, "list": list, "typed": typed, "inner": inner, "nested": nested}
	host.Write(m)
	s += fmt.Sprintln(row, list, typed, inner, nested, m)
	n := map[string]any{"int": 1, "i8": int8(1), "f": 1.0, "s": "s", "same": uint8(1), "u8": U8(1), "d": int64(1), "l": []any{1, 2}}
	host.Narrow(n)
	for _, k := range []string{"int", "i8", "f", "s", "same", "u8", "d"} {
		s += fmt.Sprintf("%s %T\n", k, n[k])
	}
	return s + fmt.Sprintf("%T %T", n["l"].([]any)[0], n["l"].([]any)[1])
}
`
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": src})
	eng := minigo.NewEngine(dir)
	eng.Bind("example.com/host", map[string]runtime.Value{
		"Replace": &runtime.GoValue{V: func(m map[string]any) {
			m["row"], m["list"] = []int{3, 4}, []any{2, "b"}
			m["typed"], m["inner"] = map[string]int{"a": 2}, map[string]any{"a": 2}
			m["nested"].([]any)[0], m["nested"].([]any)[1] = []int{5, 6}, map[string]any{"a": 3}
		}},
		"Write": &runtime.GoValue{V: func(m map[string]any) {
			m["row"].([]int)[0], m["list"].([]any)[0] = 7, 7
			m["typed"].(map[string]int)["b"], m["inner"].(map[string]any)["b"] = 7, 7
		}},
		"Narrow": &runtime.GoValue{V: func(m map[string]any) {
			m["int"], m["i8"], m["f"] = int8(1), int64(1), float32(1)
			m["l"].([]any)[1] = uint16(2)
			m["d"] = time.Duration(1)
		}},
	})
	got, err := eng.Run(context.Background(), dir, "Run")
	if err != nil {
		t.Fatal(err)
	}
	want := `[1 2] [1 a] map[a:1] map[a:1] [[5 6] map[a:3]] map[inner:map[a:2] list:[2 b] nested:[[5 6] map[a:3]] row:[3 4] typed:map[a:2]]
[7 2] [7 a] map[a:1 b:7] map[a:1 b:7] [[5 6] map[a:3]] map[inner:map[a:1 b:7] list:[7 a] nested:[[5 6] map[a:3]] row:[7 2] typed:map[a:1 b:7]]
int int8
i8 int64
f float32
s string
same uint8
u8 main.U8
d time.Duration
int uint16`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

// The same for a slice.
func TestHostReplacesSliceElements(t *testing.T) {
	const src = `package main

import (
	"fmt"

	"example.com/host"
)

func Run() string {
	row, inner := []int{1, 2}, map[string]any{"a": 1}
	s := []any{row, inner, 1, []any{row}}
	host.Replace(s)
	return fmt.Sprintf("%v %v %v %T", row, inner, s, s[2])
}
`
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": src})
	eng := minigo.NewEngine(dir)
	eng.Bind("example.com/host", map[string]runtime.Value{
		"Replace": &runtime.GoValue{V: func(s []any) {
			s[0], s[1], s[2] = []int{3, 4}, map[string]any{"a": 2}, int8(1)
			s[3].([]any)[0] = []int{5, 6}
		}},
	})
	got, err := eng.Run(context.Background(), dir, "Run")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("[1 2] map[a:1] [[3 4] map[a:2] 1 [[5 6]]] int8", got); diff != "" {
		t.Error(diff)
	}
}
