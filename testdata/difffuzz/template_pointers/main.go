package main

import (
	"fmt"
	htmpl "html/template"
	"os"
	"text/template"
)

type Inner struct{ N int }

type Data struct {
	I   *int
	S   *string
	L   *[]int
	M   *map[string]int
	In  *Inner
	Nil *Inner
	NI  *int
	Any any
}

func run(text string, v any) {
	if err := template.Must(template.New("t").Parse(text + "\n")).Execute(os.Stdout, v); err != nil {
		fmt.Println("error")
	}
	if err := htmpl.Must(htmpl.New("t").Parse(text + "\n")).Execute(os.Stdout, v); err != nil {
		fmt.Println("error")
	}
}

func main() {
	i, s, l, m := 4, "<s>", []int{1, 2}, map[string]int{"a": 1}
	d := Data{I: &i, S: &s, L: &l, M: &m, In: &Inner{3}, Any: &i}
	run("{{.I}} {{.S}} {{.L}} {{.M}} {{.In.N}} {{.Any}}", d)
	run("{{range .L}}[{{.}}]{{end}} {{index .M \"a\"}} {{len .L}} {{.M.a}}", &d)
	run("{{if .Nil}}yes{{else}}no{{end}} {{if .NI}}yes{{else}}no{{end}} {{with .I}}{{.}}{{end}}", d)
	run("{{.Nil}} {{.NI}}", d)
	run("{{.Nil.N}}", d)
	run("{{.p}} {{range .q}}{{.}}{{end}}", map[string]any{"p": &i, "q": []*string{&s, &s}})
}
