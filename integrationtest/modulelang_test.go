package integrationtest

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
)

// TestModuleLangSemantics runs one program under two go directives: before
// go1.22 a loop has one variable for all its iterations, and before go1.21
// panic(nil) recovers nil.
func TestModuleLangSemantics(t *testing.T) {
	const src = `package main

import "fmt"

type s struct{ n int }

func Run() string {
	out := ""
	var fs []func() int
	for i := 0; i < 3; i++ {
		fs = append(fs, func() int { return i })
	}
	for r := 0; r < 2; r++ {
		for _, v := range []int{1, 2} {
			fs = append(fs, func() int { return v + 10*r })
		}
	}
	for _, f := range fs {
		out += fmt.Sprint(f(), " ")
	}
	var ss []*s
	for _, x := range []s{{1}, {2}} {
		ss = append(ss, &x)
	}
	out += fmt.Sprint(*ss[0], *ss[1], " ")
	var p *[1]int
	var part []int
	for _, a := range [][1]int{{1}, {2}} {
		if p == nil {
			p, part = &a, a[:]
		}
	}
	(*p)[0] += 7
	out += fmt.Sprint(part, " ")
	for _, x := range []interface{}{[1]int{1}, [1]int{2}, "s"} {
		out += fmt.Sprint(x, " ")
	}
	func() {
		defer func() { out += fmt.Sprint(recover()) }()
		panic(nil)
	}()
	return out
}
`
	tests := []struct {
		lang string
		want string
	}{
		{"1.17", "3 3 3 22 22 22 22 {2} {2} [9] [1] [2] s <nil>"},
		{"1.21", "3 3 3 22 22 22 22 {2} {2} [9] [1] [2] s runtime error: panic called with nil argument"},
		{"1.22", "0 1 2 1 2 11 12 {1} {2} [8] [1] [2] s runtime error: panic called with nil argument"},
	}
	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			dir := t.TempDir()
			writeModule(t, dir, map[string]string{
				"go.mod":  "module example.com/old\n\ngo " + tt.lang + "\n",
				"main.go": src,
			})
			// the module of the working directory has no say
			other := t.TempDir()
			writeModule(t, other, map[string]string{"go.mod": "module example.com/other\n\ngo 1.19\n"})
			got, err := minigo.NewEngine(dir, minigo.WithWorkingDir(other)).Run(context.Background(), dir, "Run")
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Run() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
