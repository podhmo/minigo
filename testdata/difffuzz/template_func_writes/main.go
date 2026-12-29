package main

import (
	"fmt"
	"os"
	"strings"
	"text/template"
)

func main() {
	d := map[string]any{"m": map[string]any{"a": 1}, "l": []any{"p", 1}, "s": []string{"x", "y"}}
	fm := template.FuncMap{
		"set": func(m map[string]any, l []any, s []string) string {
			m["a"] = 2
			m["n"] = "q"
			l[0], l[1] = l[1], "w"
			s[0] = "z"
			strings.Map(func(r rune) rune { return r }, "a")
			fmt.Fprintln(os.Stderr)
			strings.ToUpper("a")
			fmt.Println(m, l, s)
			delete(m, "n")
			s[0], s[1] = s[1], s[0]
			fmt.Fprint(os.Stderr)
			fmt.Fprint(os.Stderr)
			fmt.Println(m, l, s)
			return ""
		},
	}
	template.Must(template.New("").Funcs(fm).Parse("{{.m}} {{.l}} {{.s}}\n{{set .m .l .s}}{{.m}} {{.l}} {{range .s}}{{.}},{{end}}{{set .m .l .s}}{{.m}} {{.l}} {{.s}}\n")).Execute(os.Stdout, d)
	fmt.Println(d)
}
