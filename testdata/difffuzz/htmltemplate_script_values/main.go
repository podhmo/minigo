// html/template prints and escapes script values, and calls no method that
// the template does not name.
package main

import (
	"html/template"
	"os"
)

type P struct {
	Name string
	n    int
}

func (p P) Hello() string { return "hi " + p.Name }

type S struct{ Name string }

func (p *S) String() string { return "<S " + p.Name + ">" }

func main() {
	t := template.Must(template.New("").Parse("{{.}}|{{.Hello}}|<a href=\"/x?q={{.}}\" title='{{.}}'>{{printf \"%v %+v %T\" . . .}}</a><script>var x = {{.}};</script>\n"))
	t.Execute(os.Stdout, P{"a", 1})
	t.Execute(os.Stdout, &P{"b", 1})
	t = template.Must(template.New("").Parse("{{.}} {{range .L}}{{.}},{{end}} {{.L}} {{print .M}} {{.M}} <script>var x = {{.L}};</script>{{len .L}}\n"))
	if err := t.Execute(os.Stdout, map[string]any{"L": []*S{{"x"}, {"y"}}, "M": map[string]S{"k": {"v"}}}); err != nil {
		panic(err)
	}
}
