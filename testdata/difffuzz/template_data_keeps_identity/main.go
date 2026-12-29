package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/template"
)

func main() {
	fm := template.FuncMap{"m": func(d map[string]any) string { return "" }}
	for _, f := range []string{"{{.dst}}", "{{m .dst}}", "{{range .l}}{{m .}}{{end}}", "x"} {
		in := map[string]any{"a": 1}
		l := []any{map[string]any{"a": 1}}
		d := map[string]any{"dst": in, "l": l}
		template.Must(template.New("").Funcs(fm).Parse(f)).Execute(io.Discard, d)
		_, ok := d["dst"].(map[string]any)
		_, ok1 := d["l"].([]any)
		_, ok2 := l[0].(map[string]any)
		in["q"] = 1
		l[0].(map[string]any)["q"] = 1
		fmt.Println(f, ok, ok1, ok2, d)
	}
	type P struct {
		X int
		y string
		M map[string]int
	}
	p := &P{1, "y", map[string]int{"a": 1}}
	f := func() int { return 1 }
	ch := make(chan int, 1)
	d2 := map[string]any{"p": p, "v": P{2, "z", nil}, "l": []any{p, P{3, "w", nil}, f, ch, nil, 1.5, "s"}, "ps": []*P{p, nil}, "vs": []P{{4, "q", nil}},
		"mm": map[string][]P{"k": {{5, "r", nil}}}, "f": f, "ch": ch, "np": (*P)(nil), "i": map[int]any{1: []int{1}}}
	template.Must(template.New("").Parse("{{.p.X}}{{range .vs}}{{.X}}{{end}}{{.l}}")).Execute(io.Discard, d2)
	fmt.Println(d2["p"] == any(p), d2["v"], d2["l"].([]any)[0] == any(p), d2["l"].([]any)[1], d2["l"].([]any)[3] == any(ch), d2["l"].([]any)[4:])
	fmt.Println(d2["ps"].([]*P)[0] == p, d2["ps"].([]*P)[1] == nil, d2["vs"].([]P)[0].y, d2["mm"].(map[string][]P)["k"][0].y, d2["f"].(func() int)(), d2["ch"] == any(ch), d2["np"].(*P) == nil, d2["i"].(map[int]any)[1].([]int))
	in := map[string]any{"a": 1}
	d := map[string]any{"dst": in}
	json.NewEncoder(os.Stdout).Encode(d)
	in["q"] = 1
	fmt.Println(d)
}
