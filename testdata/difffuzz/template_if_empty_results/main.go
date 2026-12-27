// An empty or nil result of a method is false in a template's if.
package main

import (
	"os"
	"text/template"
)

type Fl interface{ Names() []string }
type C struct{ fs []Fl }

func (c *C) Vis() []Fl {
	var r []Fl
	for _, f := range c.fs {
		r = append(r, f)
	}
	return r
}
func (c *C) Emp() []Fl         { return []Fl{} }
func (c *C) M() map[string]int { return nil }
func (c *C) S() []string       { return nil }
func (c *C) I() any            { return nil }
func (c *C) F() Fl             { return nil }
func (c *C) P() *C             { return nil }
func (c *C) Hid() (r []Fl)     { return visible(c.fs) }
func visible(fl []Fl) []Fl {
	var v []Fl
	for _, f := range fl {
		v = append(v, f)
	}
	return v
}

func main() {
	t := template.Must(template.New("").Parse("{{if .Vis}}vis{{end}} {{if .Emp}}emp{{end}} {{if .M}}m{{end}} {{if .S}}s{{end}} {{if .I}}i{{end}} {{if .F}}f{{end}} {{if .P}}p{{end}} {{if .Hid}}hid{{end}}|\n"))
	if err := t.Execute(os.Stdout, &C{}); err != nil {
		panic(err)
	}
}
