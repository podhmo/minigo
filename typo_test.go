package minigo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/runtime"
)

func writeTypoModule(t *testing.T, mainSrc string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/typomod\n\ngo 1.26\n",
		"main.go": mainSrc,
		"lib/lib.go": `package lib

type Stringer interface { String() string }
type stringe interface{}
func Println(v any) {}
func Stringex() {}
func xprintf() {}
`,
		"lazy/lazy.go": `package lazy

func Println(v any) {}
func init() { panic("lazy package initialized") }
`,
	}
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func runTypoFile(t *testing.T, e *minigo.Engine, dir string) error {
	t.Helper()
	_, err := e.RunFile(t.Context(), filepath.Join(dir, "main.go"), "main")
	if err == nil {
		t.Fatal("RunFile succeeded, want undefined-name error")
	}
	return err
}

func TestUndefinedNameSuggestions(t *testing.T) {
	t.Run("source package member", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/typomod/lib"
func main() { lib.Printl("x") }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: lib.Printl (did you mean `Println`?)") {
			t.Fatalf("error = %v, want Println candidate", err)
		}
	})

	t.Run("source package type member filters non-types", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/typomod/lib"
func main() { var x lib.Stringe; _ = x }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: lib.Stringe (did you mean `Stringer`?)") {
			t.Fatalf("error = %v, want only Stringer candidate", err)
		}
		if strings.Contains(err.Error(), "`stringe`") {
			t.Fatalf("error = %v, must not suggest unexported stringe", err)
		}
	})

	t.Run("host package type member filters non-types", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "fmt"
func main() { var x fmt.Stringe; _ = x }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: fmt.Stringe (did you mean `Stringer`?)") {
			t.Fatalf("error = %v, want only Stringer candidate", err)
		}
	})

	t.Run("host package type member omits function candidates", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "fmt"
func main() { var x fmt.Printl; _ = x }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: fmt.Printl") {
			t.Fatalf("error = %v, want undefined fmt.Printl", err)
		}
		if strings.Contains(err.Error(), "`Println`") {
			t.Fatalf("error = %v, must not suggest function Println as a type", err)
		}
	})

	t.Run("source package member hides unexported candidates", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/typomod/lib"
func main() { lib.Xprintf() }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: lib.Xprintf") {
			t.Fatalf("error = %v, want undefined lib.Xprintf", err)
		}
		if strings.Contains(err.Error(), "did you mean") {
			t.Fatalf("error = %v, must not suggest unexported xprintf", err)
		}
	})

	t.Run("dot imported package member", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import . "example.com/typomod/lib"
func main() { Printl("x") }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: Printl (did you mean `Println`?)") {
			t.Fatalf("error = %v, want dot-imported Println candidate", err)
		}
	})

	t.Run("dot import candidates do not initialize the package", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import . "example.com/typomod/lazy"
func main() { Printl("x") }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: Printl (did you mean `Println`?)") {
			t.Fatalf("error = %v, want lazy Println candidate without init panic", err)
		}
	})

	t.Run("package global", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
var count = 1
func main() { println(coun) }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: coun (did you mean `count`?)") {
			t.Fatalf("error = %v, want count candidate", err)
		}
	})

	t.Run("double underscore package global", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
var __count = 1
func main() { println(__coun) }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: __coun (did you mean `__count`?)") {
			t.Fatalf("error = %v, want __count candidate", err)
		}
	})

	t.Run("import qualifier", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/typomod/lib"
func main() { lb.Println("x") }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: lb (did you mean `lib`?)") {
			t.Fatalf("error = %v, want lib candidate", err)
		}
	})

	t.Run("builtin", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
func main() { prinln("x") }
`)
		err := runTypoFile(t, minigo.NewEngine(dir, testAssets), dir)
		if !strings.Contains(err.Error(), "undefined: prinln (did you mean `println`?)") {
			t.Fatalf("error = %v, want println candidate", err)
		}
	})

	t.Run("bound package member", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/hostlib"
func main() { hostlib.Printl("x") }
`)
		e := minigo.NewEngine(dir, testAssets)
		e.Bind("example.com/hostlib", map[string]runtime.Value{
			"Println": minigo.WrapFunc("hostlib.Println", func(any) {}),
		})
		err := runTypoFile(t, e, dir)
		if !strings.Contains(err.Error(), "undefined: hostlib.Printl (did you mean `Println`?)") {
			t.Fatalf("error = %v, want bound Println candidate", err)
		}
	})

	t.Run("exported candidate survives hidden crowd", func(t *testing.T) {
		dir := writeTypoModule(t, `package main
import "example.com/hostlib"
func main() { hostlib.Zprintf("x") }
`)
		e := minigo.NewEngine(dir, testAssets)
		symbols := map[string]runtime.Value{}
		for _, name := range []string{"aprintf", "bprintf", "cprintf", "Éprintf"} {
			symbols[name] = minigo.WrapFunc("hostlib."+name, func(any) {})
		}
		e.Bind("example.com/hostlib", symbols)
		err := runTypoFile(t, e, dir)
		if !strings.Contains(err.Error(), "undefined: hostlib.Zprintf (did you mean `Éprintf`?)") {
			t.Fatalf("error = %v, want exported Éprintf candidate", err)
		}
	})
}
