package main

import (
	"errors"
	"fmt"
	"html/template"
	"net"
	"os"
	"reflect"
)

type page struct {
	Body template.HTML
	U    template.URL
	Any  any
	L    []template.HTML
}

func main() {
	t := template.Must(template.New("x").Parse("{{.Body}}|{{.Any}}|{{range .L}}{{.}}{{end}}|<a href=\"{{.U}}\">\n"))
	p := page{"<b>", "javascript:1", template.HTML("<i>"), []template.HTML{"<u>", "<p>"}}
	fmt.Println(t.Execute(os.Stdout, p))
	fmt.Println(t.Execute(os.Stdout, map[string]any{"Body": template.HTML("<b>")[:2], "U": template.URL("a:b"), "Any": "<x>", "L": nil}))
	f := func(s string) template.HTML { return template.HTML("<" + s + ">") }
	tt := template.Must(template.New("y").Funcs(template.FuncMap{"f": f}).Parse("{{f \"q\"}}\n"))
	fmt.Println(tt.Execute(os.Stdout, nil))
	var err error = net.UnknownNetworkError("zz")
	fmt.Println(err, err.(net.UnknownNetworkError).Temporary())
	var u net.UnknownNetworkError
	fmt.Println(errors.As(fmt.Errorf("x %w", err), &u), u, string(u))
	fmt.Println(reflect.TypeOf(p.Body), reflect.ValueOf(p.Body).Kind(), reflect.TypeOf(p).Field(0).Type, reflect.ValueOf(p.L).Index(0).Interface().(template.HTML))
	fmt.Printf("%#v %q %s\n", p.Body, p.Body, p.Body)
	fmt.Printf("%v %+v\n", p, []any{p.Body})
	fmt.Println(template.HTMLEscaper(p.Body), template.HTMLEscapeString(string(p.Body)))
	ip := net.ParseIP("10.0.0.1")
	fmt.Println(ip, net.InvalidAddrError("bad").Error())
	switch v := any(p.Body).(type) {
	case string:
		fmt.Println("s", v)
	case template.HTML:
		fmt.Println("h", v)
	}
	fmt.Println(any(p.Body) == any(template.HTML("<b>")), any(p.Body) == any("<b>"))
}
