package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
)

// TestGenIntrinsicsBindAs: a package whose declared name differs from its
// last import-path element gets a BindAs option in the generated table, so
// scripts can refer to it by its declared name.
func TestGenIntrinsicsBindAs(t *testing.T) {
	for _, tc := range []struct {
		dir, pkg string
		bindAs   bool
	}{
		{dir: "goldmark-alert", pkg: "alert", bindAs: true},
		{dir: "plain", pkg: "plain", bindAs: false},
	} {
		t.Run(tc.dir, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.24\n")
			writeFile(t, filepath.Join(root, tc.dir, "lib.go"), "package "+tc.pkg+"\n\nfunc Hello() string { return \"hi\" }\n")
			out := t.TempDir()
			e := minigo.NewEngine(root)
			if err := genOne(context.Background(), e, out, filepath.Join(root, tc.dir)); err != nil {
				t.Fatalf("genOne: %v", err)
			}
			b, err := os.ReadFile(filepath.Join(out, "example.com", "m", tc.dir, "install.go"))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Contains(string(b), `minigo.BindAs("`+tc.pkg+`")`)
			if diff := cmp.Diff(tc.bindAs, got); diff != "" {
				t.Fatalf("BindAs emitted mismatch (-want +got):\n%s\n%s", diff, b)
			}
		})
	}
}

// TestGenIntrinsicsExternalModule builds and runs the generated tables in
// a module of their own: they may use only what an embedding app can
// import, and every exported constant must compile.
func TestGenIntrinsicsExternalModule(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	// a workspace needs at least the go version of its modules
	goLine := regexp.MustCompile(`(?m)^go .+$`).FindString(string(gomod))
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/app\n\ngo 1.24\n")
	writeFile(t, filepath.Join(root, "go.work"), goLine+"\n\nuse (\n\t.\n\t"+strconv.Quote(repo)+"\n)\n")
	writeFile(t, filepath.Join(root, "lib", "lib.go"), `package lib

import (
	"errors"
	"math"
)

const (
	Small        = 42
	Mid          = 1 << 40
	Min          = -1 << 63
	Max          = 18446744073709551615
	MaxUint64    = math.MaxUint64
	Typed uint64 = 1 << 63
	Huge         = 1 << 100
	NegHuge      = -1 << 100
	HugeFloat    = 1e400
	Float        = 1.5
	Str          = "s"
)

type Point struct{ X, Y int }

func Sum(p Point) int { return p.X + p.Y }

var ErrEmpty = errors.New("empty")

func Len(s string) (int, error) {
	if s == "" {
		return 0, ErrEmpty
	}
	return len(s), nil
}

func Check(s string) error { _, err := Len(s); return err }

func Find(s string) (*Point, error) {
	n, err := Len(s)
	if err != nil {
		return nil, err
	}
	return &Point{X: n}, nil
}

func Split(s string) (head string, rest []string, err error) {
	if s == "" {
		return "", nil, ErrEmpty
	}
	return s[:1], []string{s[1:], "end"}, nil
}

func Raw() ([]byte, error)    { return []byte("raw"), nil }
func Sized() (uint8, error)   { return 200, nil }
func Joined(xs ...string) int { return len(xs) }

func init() { println("lib init") }
`)
	// the names of the generated file's own imports
	writeFile(t, filepath.Join(root, "runtime", "lib.go"), "package runtime\n\nfunc Name() string { return \"runtime\" }\n")
	// nothing the table can refer to by value
	writeFile(t, filepath.Join(root, "typesonly", "lib.go"), "package typesonly\n\ntype ID int\n\nfunc Map[T any](x T) T { return x }\n")
	writeFile(t, filepath.Join(root, "floatonly", "lib.go"), "package floatonly\n\nconst Huge = 1e400\n")
	writeFile(t, filepath.Join(root, "wideonly", "lib.go"), "package wideonly\n\nconst Mask = 1<<128 - 1\n")
	// a wide constant that differs per target
	writeFile(t, filepath.Join(root, "target", "lib.go"), "//go:build !386\n\npackage target\n\nconst Wide = -1<<100 - 64\n")
	writeFile(t, filepath.Join(root, "target", "lib_386.go"), "package target\n\nconst Wide = -1<<100 - 32\n")
	// reading Len must not run the initializers
	writeFile(t, filepath.Join(root, "initvar", "lib.go"), `package initvar

import "os"

var Arr = [2]int{create(), 0}

const Len = len(Arr)

func create() int { os.WriteFile("initialized", nil, 0o644); return 1 }

func init() { create() }
`)
	writeFile(t, filepath.Join(root, "script", "main.go"), `package main

import (
	"errors"
	"fmt"

	"example.com/app/lib"
	"example.com/app/runtime"
	"example.com/app/target"
	_ "example.com/app/typesonly"
	"example.com/app/wideonly"
)

func main() {
	var u uint64 = lib.Max
	fmt.Println(lib.Small, lib.Mid>>30, lib.Min>>40, u, u == lib.MaxUint64, lib.Float, lib.Str)
	fmt.Println(lib.Huge>>98, lib.NegHuge>>98, lib.HugeFloat/1e399)
	fmt.Println(target.Wide+1<<100, uint64(wideonly.Mask>>70), wideonly.Mask&255)
	fmt.Println(lib.Sum(lib.Point{X: 1, Y: 2}), runtime.Name())

	for _, s := range []string{"abc", ""} {
		n, err := lib.Len(s)
		fmt.Println(n, err, err == nil, errors.Is(err, lib.ErrEmpty))
		if err := lib.Check(s); err != nil {
			fmt.Println("check:", err.Error(), errors.Is(fmt.Errorf("wrap: %w", err), lib.ErrEmpty))
		}
		p, err := lib.Find(s)
		fmt.Println(p == nil, err)
		if p != nil {
			fmt.Println(p.X)
		}
		head, rest, err := lib.Split(s)
		fmt.Println(head, len(rest), rest == nil, err)
		rest = append(rest, "more")
		fmt.Println(rest, lib.Joined(rest...))
	}
	lib.Check("") // the error is dropped, as in Go
	raw, _ := lib.Raw()
	size, _ := lib.Sized()
	fmt.Println(string(raw), size+100)
	fmt.Printf("%T %T\n", raw, size)
	fmt.Println(length("abcd"))
	fmt.Println(length(""))
}

func length(s string) (int, error) { return lib.Len(s) }
`)
	writeFile(t, filepath.Join(root, "main.go"), `package main

import (
	"context"
	"fmt"
	"os"

	lib "example.com/app/bind/example.com/app/lib"
	rt "example.com/app/bind/example.com/app/runtime"
	target "example.com/app/bind/example.com/app/target"
	typesonly "example.com/app/bind/example.com/app/typesonly"
	wideonly "example.com/app/bind/example.com/app/wideonly"
	"github.com/podhmo/minigo"
)

func main() {
	e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
	lib.Bind(e)
	rt.Bind(e)
	target.Bind(e)
	typesonly.Bind(e)
	wideonly.Bind(e)
	if _, err := e.Run(context.Background(), "./script", "main"); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
`)
	t.Chdir(root)
	refs := []string{"./lib", "./runtime", "./typesonly", "./floatonly", "./wideonly", "./target", "./initvar"}
	if err := genIntrinsics(t.Context(), append([]string{"-output", "bind"}, refs...)); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat("initialized"); err == nil {
		t.Error("generation ran a package's initializers")
	}

	goCmd := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Env = append(os.Environ(), "GOWORK="+filepath.Join(root, "go.work"), "GOFLAGS=")
		cmd.Env = append(cmd.Env, env...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("go %s: %v\n%s%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
		}
		return stdout.String()
	}
	// the same scripts read the package's source with plain go
	want := goCmd(nil, "run", "./script")
	if diff := cmp.Diff(want, goCmd(nil, "run", ".")); diff != "" {
		t.Errorf("script output mismatch (-go +minigo):\n%s", diff)
	}
	// the tables generated here also hold where int has 32 bits
	linux386 := []string{"GOOS=linux", "GOARCH=386"}
	goCmd(linux386, "vet", "./bind/...")
	if goruntime.GOOS == "linux" && goruntime.GOARCH == "amd64" {
		if diff := cmp.Diff(goCmd(linux386, "run", "./script"), goCmd(linux386, "run", ".")); diff != "" {
			t.Errorf("script output on 386 mismatch (-go +minigo):\n%s", diff)
		}
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
