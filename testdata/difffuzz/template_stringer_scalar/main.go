package main

import (
	"fmt"
	"os"
	"text/template"
)

type J int

func (i J) String() string { return "J!" }

type K string

func (i K) String() string { return "K!" }

type N struct {
	V J
	W K
	L []J
	E error
	T fmt.Stringer
}

func x(t string, v any) {
	if err := template.Must(template.New("").Parse(t+"\n")).Execute(os.Stdout, v); err != nil {
		fmt.Println(err)
	}
}
func main() {
	a := N{V: 4, W: "w", L: []J{1, 2}, T: J(3)}
	x("{{.V}} {{.W}} {{.L}} {{range .L}}{{.}}{{end}} {{.T}} {{eq .V 4}} {{if .V}}t{{end}} {{printf \"%v %d\" .V .V}}", a)
	x("{{.v}} {{.w}} {{range $i := .l}}{{$i}}{{end}}", map[string]any{"v": a.V, "w": a.W, "l": a.L})
	x("{{range $k,$i := .}}{{$k}}{{$i}}{{end}}", map[J]J{1: 2})
	x("{{.}}", J(3))
}
