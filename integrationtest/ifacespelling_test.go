package integrationtest

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
)

// TestInterfaceSpelling pins the spellings of anonymous interfaces that a
// single-package difffuzz case cannot hold: unexported methods of two
// packages, and literals go rejects because they contain themselves, which
// must not recurse forever.
func TestInterfaceSpelling(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype I interface { seal(); A() }\n",
		"b/b.go": "package b\n\ntype I interface { seal(); B() }\n",
		"main.go": `package main

import (
	"fmt"
	"reflect"

	"example.com/m/a"
	"example.com/m/b"
)

type Loop interface{ M() []interface{ Loop } }

type Param interface {
	F(func(interface{ Param; G() }))
	String() string
}

func Packages() string { return fmt.Sprintf("%T", []interface{ b.I; a.I }{}) }
func Result() string { return fmt.Sprintf("%T", []interface{ Loop }{}) }
func Argument() string { return reflect.TypeOf(struct{ X interface{ Param; K() } }{}).String() }
func Below() string { return fmt.Sprintf("%T", []interface{ N() interface{ Loop; fmt.Stringer } }{}) }
`,
	})
	e := minigo.NewEngine(dir)
	for fn, want := range map[string]string{
		"Packages": "[]interface { A(); B(); a.seal(); b.seal() }",
		"Result":   "[]interface { main.Loop }",
		"Argument": "struct { X interface { K(); main.Param } }",
		"Below":    "[]interface { N() interface { fmt.Stringer; main.Loop } }",
	} {
		t.Run(fn, func(t *testing.T) {
			got, err := e.NewSession().Run(context.Background(), dir, fn)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}
