package main

import (
	"fmt"
	"os"
	"text/template"
)

type V struct{ N int }

func (v *V) Add(o int) int                             { return v.N + o }
func (v V) Join(a string, b ...string) (string, error) { return fmt.Sprint(v.N, a, b), nil }
func (v V) Get() int                                   { return v.N }
func (v V) Self() V                                    { return v }

type L []int

func (l L) At(i int) int { return l[i] }

type I interface{ Add(int) int }

func main() {
	run := func(s string, d any) {
		if err := template.Must(template.New("x").Parse(s)).Execute(os.Stdout, d); err != nil {
			fmt.Print(err)
		}
		fmt.Println()
	}
	run("{{.Get}}", V{1})
	run("{{.Add 2}}", &V{1})
	run("{{.Join \"a\" \"b\"}}", V{1})
	run("{{.Self.Join \"a\"}}", V{1})
	run("{{.v.Add 4}}", map[string]any{"v": &V{2}})
	run("{{.v.Add 4}}", map[string]I{"v": &V{2}})
	run("{{$x := .}}{{$x.Add 4}} {{3 | $x.Add}}", &V{1})
	run("{{.At 1}}", L{1, 5})
	run("{{range .}}{{.Add 1}}{{end}}", []*V{{1}, {2}})
	run("{{with .}}{{.Self.Self.Join \"q\"}}{{end}}", V{1})
}
