package integrationtest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/podhmo/minigo"
)

// Templates read files like the os package does: below the engine's working
// directory, and only where the engine allows it.
func TestTemplateFilesStayInAllowedRoots(t *testing.T) {
	const src = `package main

import (
	"bytes"
	ht "html/template"
	"reflect"
	"strings"
	"text/template"
)

func text(t *template.Template, err error) string {
	if err != nil {
		return "error"
	}
	var b bytes.Buffer
	for _, x := range t.Templates() {
		if err := x.Execute(&b, nil); err != nil {
			return err.Error()
		}
	}
	return b.String()
}

func html(t *ht.Template, err error) string {
	if err != nil {
		return "error"
	}
	var b bytes.Buffer
	for _, x := range t.Templates() {
		if x.Tree != nil {
			x.Execute(&b, nil)
		}
	}
	return b.String()
}

func Run(name, glob string) string {
	var out []string
	add := func(s string) { out = append(out, s) }
	try := func(f func() string) {
		defer func() {
			if r := recover(); r != nil {
				add("error")
			}
		}()
		add(f())
	}
	try(func() string { return text(template.ParseFiles(name)) })
	try(func() string { return text(template.ParseGlob(glob)) })
	try(func() string { return text(template.New("a.txt").ParseFiles(name)) })
	try(func() string { return text(template.New("a.txt").ParseGlob(glob)) })
	try(func() string { return html(ht.ParseFiles(name)) })
	try(func() string { return html(ht.ParseGlob(glob)) })
	try(func() string { return html(ht.New("a.txt").ParseFiles(name)) })
	try(func() string { return html(ht.New("a.txt").ParseGlob(glob)) })
	try(func() string { f := template.New("a.txt").ParseFiles; return text(f(name)) })
	try(func() string { return text((*template.Template).ParseFiles(template.New("a.txt"), name)) })
	try(func() string {
		r := reflect.ValueOf(template.New("a.txt")).MethodByName("ParseGlob").Call([]reflect.Value{reflect.ValueOf(glob)})
		if !r[1].IsNil() {
			return "error"
		}
		return text(r[0].Interface().(*template.Template), nil)
	})
	try(func() string {
		r := reflect.ValueOf(template.ParseFiles).Call([]reflect.Value{reflect.ValueOf(name)})
		if !r[1].IsNil() {
			return "error"
		}
		return text(r[0].Interface().(*template.Template), nil)
	})
	try(func() string {
		var b bytes.Buffer
		t := template.Must(template.New("x").Funcs(template.FuncMap{"read": template.ParseFiles}).Parse("{{(read .).Name}}"))
		if err := t.Execute(&b, name); err != nil {
			return "error"
		}
		return "ok"
	})
	for _, call := range []string{"(.t.ParseFiles .name).Name", "(.t.ParseGlob .glob).Name"} {
		try(func() string {
			var b bytes.Buffer
			t := template.Must(template.New("x").Parse("{{" + call + "}}"))
			if err := t.Execute(&b, map[string]any{"t": template.New("y"), "name": name, "glob": glob}); err != nil {
				return "error"
			}
			return "ok"
		})
	}
	return strings.Join(out, " ")
}
`
	dir, outside := t.TempDir(), t.TempDir()
	writeModule(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": src, "in/a.txt": "ok"})
	writeModule(t, outside, map[string]string{"a.txt": "secret"})
	run := func(name, glob string, opts ...minigo.Option) any {
		got, err := minigo.NewEngine(dir, opts...).Run(context.Background(), dir, "Run", name, glob)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const all = "ok ok ok ok ok ok ok ok ok ok ok ok ok ok ok"
	const none = "error error error error error error error error error error error error error error error"
	const read = "secret secret secret secret secret secret secret secret secret secret secret secret ok ok ok"
	roots := minigo.WithAllowedRoots(dir)
	for _, tt := range []struct {
		name string
		got  any
		want string
	}{
		{"relative", run("in/a.txt", "in/*.txt"), all},
		{"relative, restricted", run("in/a.txt", "in/*.txt", roots), all},
		{"outside", run(filepath.Join(outside, "a.txt"), filepath.Join(outside, "*.txt")), read},
		{"outside, restricted", run(filepath.Join(outside, "a.txt"), filepath.Join(outside, "*.txt"), roots), none},
	} {
		if diff := cmp.Diff(tt.want, tt.got); diff != "" {
			t.Errorf("%s: %s", tt.name, diff)
		}
	}
}
