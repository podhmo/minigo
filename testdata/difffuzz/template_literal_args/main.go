package main

import (
	"fmt"
	"os"
	"text/template"
	"time"
)

type E struct{}

func (E) Echo(c complex64) complex64 { return c }
func (E) U(u uint64) uint64          { return u }
func (E) F(f float32) float32        { return f }
func (E) One(a int) int              { return a }

func (E) Any(x any) string { return fmt.Sprintf("%T %v", x, x) }
func (E) Vals(b bool, s string, xs ...int8) string {
	return fmt.Sprint(b, s, xs)
}
func (E) Err(e error) string { return fmt.Sprint(e) }

func main() {
	n := 0
	run := func(s string, d any) {
		t, err := template.New("t").Funcs(template.FuncMap{"bump": func() time.Duration { n++; return 1 }}).Parse(s)
		if err != nil {
			fmt.Println("parse", err)
			return
		}
		fmt.Println(t.Execute(os.Stdout, d), n)
	}
	run("{{.Add (bump) (bump)}}\n", time.Time{})
	run("{{.One (bump) (bump)}}\n", E{})
	run("{{.Echo 1i}}\n", E{})
	run("{{.Echo 1}}\n", E{})
	run("{{.U 18446744073709551615}}\n", E{})
	run("{{.U 1e3}}\n", E{})
	run("{{.F 1.5}}\n", E{})
	run("{{.U 1.5}}\n", E{})
	run("{{.One 'a'}}\n", E{})
	run("{{.One 1i}}\n", E{})
	for _, x := range []string{"1", "1.5", "'a'", "0x10", "1e3", "1i", "0i", `"s"`, "true", "18446744073709551615", "nil", "300"} {
		run("{{.Any "+x+"}}\n", E{})
		run("{{.One "+x+"}}\n", E{})
		run("{{.Vals true "+x+"}}\n", E{})
		run("{{.Vals "+x+" `q` 1}}\n", E{})
		run("{{.Vals false `q` 1 "+x+"}}\n", E{})
		run("{{.Err "+x+"}}\n", E{})
	}
	run("{{1 | .One}} {{2 | .Vals true `x` 1}}\n", E{})
	run("{{.Vals (bump)}}\n", E{})
	for _, x := range []string{".x", "$.x", ".", "(.x)", ".m.x", "$"} {
		run("{{.e.One "+x+"}}\n", map[string]any{"e": E{}, "x": "s", "m": map[string]int8{"x": 1}})
		run("{{.x | .e.Vals true "+x+"}}\n", map[string]any{"e": E{}, "x": "s", "m": map[string]int8{"x": 1}})
	}
	run("{{bump | .One 1}}\n", E{})
}
