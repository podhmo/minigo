package navigate

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// files is a small module: a type with fields and methods over two files,
// a same-named symbol in two packages, tests, an excluded file, a file
// with a syntax error, and a nested module.
var files = map[string]string{
	"go.mod": "module example.com/app\n\ngo 1.26\n",
	"store/store.go": `// Package store keeps things.
package store

import "io"

// Status is a state.
type Status int

const (
	// Open is the first.
	Open Status = iota
	Closed
)

const Limit = 10 // per page

// Base is embedded.
type Base struct{ ID int }

// Store holds rows.
type Store struct {
	Base
	// Rows are the rows.
	Rows, Extra []string
	w           io.Writer
}

// New makes a Store.
func New(
	w io.Writer,
	names ...string,
) (*Store, error) {
	return &Store{w: w}, nil
}

type Saver interface {
	io.Closer
	// Save writes.
	Save(name string) error
}
`,
	"store/save.go": `package store

// Save implements Saver.
func (s *Store) Save(name string) error { return nil }

func (b *Pair[K, V]) Get(k K) V { panic(0) }

type Pair[K comparable, V any] struct{}

var _ Saver
`,
	"store/save_plan9.go":     "package store\n\nfunc plan9only() {}\n",
	"store/store_test.go":     "package store\n\nfunc helper() {}\n",
	"store/store_ext_test.go": "package store_test\n\nfunc External() {}\n",
	"web/web.go":              "package web\n\nfunc New() {}\n\nfunc Serve() {}\n",
	"broken/broken.go":        "package broken\n\nfunc Fine() {}\n\nfunc Bad( {\n",
	"yaml.v3/yaml.go":         "package yaml\n\ntype Node struct{}\n",
	"nested/go.mod":           "module example.com/nested\n",
	"nested/n.go":             "package nested\n\nfunc InNested() {}\n",
}

func navigator(t *testing.T) *Navigator {
	t.Helper()
	return writeModule(t, files)
}

func TestOutline(t *testing.T) {
	n := navigator(t)
	fs, err := n.Outline("example.com/app/store")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.File+" "+f.Package)
		for _, d := range f.Decls {
			got = append(got, "  "+d.Signature)
			for _, m := range d.Members {
				got = append(got, "    "+m.Signature)
			}
		}
	}
	want := []string{
		"store/save.go example.com/app/store",
		"  func (s *Store) Save(name string) error",
		"  type Pair[K comparable, V any] struct",
		"    func (b *Pair[K, V]) Get(k K) V",
		"store/store.go example.com/app/store",
		"  type Status int",
		"  const Open Status",
		"  const Closed",
		"  const Limit = 10",
		"  type Base struct",
		"  type Store struct",
		"  func New(w io.Writer, names ...string) (*Store, error)",
		"  type Saver interface",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("outline mismatch (-want +got):\n%s", diff)
	}
	wantNotes := []string{
		"example.com/app/store: 2 test file(s) not listed; name a file to see its outline",
		"1 file(s) not read because of build constraints: store/save_plan9.go",
	}
	if diff := cmp.Diff(wantNotes, n.Notes()); diff != "" {
		t.Errorf("notes mismatch (-want +got):\n%s", diff)
	}
}

func TestOutlineFile(t *testing.T) {
	n := navigator(t)
	fs, err := n.Outline("store/store_ext_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || len(fs[0].Decls) != 1 {
		t.Fatalf("got %d files, want one with one decl", len(fs))
	}
	if diff := cmp.Diff("example.com/app/store_test.External", fs[0].Decls[0].Symbol); diff != "" {
		t.Errorf("symbol mismatch (-want +got):\n%s", diff)
	}
}

func TestDefSource(t *testing.T) {
	n := navigator(t)
	for _, tc := range []struct{ symbol, want string }{
		{"Store.Save", "// Save implements Saver.\nfunc (s *Store) Save(name string) error { return nil }"},
		// The value of an iota const is only readable with its group.
		{"Closed", "const (\n\t// Open is the first.\n\tOpen Status = iota\n\tClosed\n)"},
		{"Limit", "const Limit = 10 // per page"},
		{"Store.Extra", "\t// Rows are the rows.\n\tRows, Extra []string"},
		{"Saver.Save", "\t// Save writes.\n\tSave(name string) error"},
	} {
		ds, err := n.Def(tc.symbol)
		if err != nil {
			t.Errorf("Def(%s): %v", tc.symbol, err)
			continue
		}
		if diff := cmp.Diff(tc.want, ds[0].Source); diff != "" {
			t.Errorf("Def(%s) mismatch (-want +got):\n%s", tc.symbol, diff)
		}
		if got := ds[0].EndLine - ds[0].SourceLine; got != strings.Count(tc.want, "\n") {
			t.Errorf("Def(%s): %d-%d does not span the source", tc.symbol, ds[0].SourceLine, ds[0].EndLine)
		}
	}
}

func TestFind(t *testing.T) {
	n := navigator(t)
	for _, tc := range []struct{ symbol, want string }{
		{"example.com/app/store.New", "example.com/app/store.New"},
		{"./store.New", "example.com/app/store.New"},
		{"store.New", "example.com/app/store.New"},
		{"app/store.Store.Rows", "example.com/app/store.Store.Rows"},
		{"store.Store.Base", "example.com/app/store.Store.Base"},
		{"Pair.Get", "example.com/app/store.Pair.Get"},
		{"example.com/app/yaml.v3.Node", "example.com/app/yaml.v3.Node"},
		{"yaml.Node", "example.com/app/yaml.v3.Node"},
		{"example.com/app/store_test.External", "example.com/app/store_test.External"},
		{"helper", "example.com/app/store.helper"},
		{"Fine", "example.com/app/broken.Fine"},
		{"strings.Builder.Grow", "strings.Builder.Grow"},
		{"(*Store).Save", "example.com/app/store.Store.Save"},
		{"./store.(*Store).Save", "example.com/app/store.Store.Save"},
		{"(*Pair[K, V]).Get", "example.com/app/store.Pair.Get"},
		{"./store.(Pair[string, []int]).Get", "example.com/app/store.Pair.Get"},
		{"store.(Saver).Save", "example.com/app/store.Saver.Save"},
		{"(*example.com/app/store.Store).Save", "example.com/app/store.Store.Save"},
	} {
		ds, err := n.Def(tc.symbol)
		if err != nil {
			t.Errorf("Def(%s): %v", tc.symbol, err)
			continue
		}
		if diff := cmp.Diff(tc.want, ds[0].Symbol); diff != "" {
			t.Errorf("Def(%s) mismatch (-want +got):\n%s", tc.symbol, diff)
		}
	}
}

func TestFindErrors(t *testing.T) {
	n := navigator(t)
	for _, tc := range []struct {
		symbol string
		want   []string
	}{
		{"New", []string{"New is ambiguous", "example.com/app/store.New  (store/store.go:", "example.com/app/web.New  (web/web.go:"}},
		{"example.com/app/store.Nwe", nil},
		{"example.com/app/store.Store.Svae", []string{"did you mean `Store.Save`?", "Store embeds Base"}},
		{"Store.Svae", []string{"no symbol Store.Svae in module example.com/app", "did you mean `Store.Save`?"}},
		{"strings.NoSuch", []string{"package strings has no NoSuch"}},
		{"./missing.X", []string{"no Go package in that directory"}},
		{"store/store.go:3:1", []string{"not a symbol"}},
		{"store.", []string{"not a symbol"}},
		{"plan9only", []string{"no symbol plan9only"}},
		{"./store", []string{"./store is a package, not a symbol; write ./store.Name"}},
		{"app/store", []string{"app/store is a package, not a symbol"}},
		{"(*Store).Svae", []string{"did you mean `Store.Save`?"}},
	} {
		_, err := n.Def(tc.symbol)
		if err == nil {
			t.Errorf("Def(%s): no error", tc.symbol)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("Def(%s) = %q, want it to contain %q", tc.symbol, err, want)
			}
		}
	}
}

func TestDoc(t *testing.T) {
	n := navigator(t)
	n.Bound = func(path string) ([]string, bool) {
		return []string{"New", "Store"}, path == "example.com/app/store"
	}
	p, _, err := n.Doc("store")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range p.Decls {
		got[d.name] = d.Binding
	}
	want := map[string]string{
		"New": BindingBound, "Store": BindingBound, "Base": BindingMissing, "Saver": BindingMissing, "Pair": BindingMissing,
		"Status": BindingMissing, "Open": BindingMissing, "Closed": BindingMissing, "Limit": BindingMissing,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("bindings mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff("Package store keeps things.", p.Doc); diff != "" {
		t.Errorf("package doc mismatch (-want +got):\n%s", diff)
	}

	_, ds, err := n.Doc("store.Store")
	if err != nil {
		t.Fatal(err)
	}
	var members []string
	for _, m := range ds[0].Members {
		members = append(members, m.Signature+" // "+m.Doc)
	}
	wantMembers := []string{
		"Base // ",
		"Rows []string // Rows are the rows.",
		"Extra []string // Rows are the rows.",
		"func (s *Store) Save(name string) error // Save implements Saver.",
	}
	if diff := cmp.Diff(wantMembers, members); diff != "" {
		t.Errorf("members mismatch (-want +got):\n%s", diff)
	}
}

func TestSymbols(t *testing.T) {
	n := navigator(t)
	names := func(ds []*Decl) (out []string) {
		for _, d := range ds {
			out = append(out, d.Symbol)
		}
		return out
	}
	ds, total, err := n.Symbols("save", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.com/app/store.Store.Save", "example.com/app/store.Saver.Save", "example.com/app/store.Saver"}
	if diff := cmp.Diff(want, names(ds)); diff != "" {
		t.Errorf("Symbols(save) mismatch (-want +got):\n%s", diff)
	}
	if total != len(ds) {
		t.Errorf("total = %d, want %d", total, len(ds))
	}
	ds, total, err = n.Symbols("new", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || total != 2 {
		t.Errorf("Symbols(new, 1) = %d of %d, want 1 of 2", len(ds), total)
	}
	if ds, _, _ := n.Symbols("InNested", 0); len(ds) != 0 {
		t.Errorf("found %v in a nested module", names(ds))
	}
	notes := strings.Join(n.Notes(), "\n")
	for _, want := range []string{"broken/broken.go: syntax error", "1 nested module(s) not searched"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
}

func TestNotesBuildExpr(t *testing.T) {
	n := writeModule(t, map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.26\n",
		"a.go":       "package m\n",
		"story.go":   "// Copyright.\n\n//go:build story && !e2e\n\n// Package m.\npackage m\n",
		"x_test.go":  "//go:build e2e\n\npackage m\n",
		"y_plan9.go": "package m\n",
	})
	if _, _, err := n.Symbols("x", 0); err != nil {
		t.Fatal(err)
	}
	want := []string{"3 file(s) not read because of build constraints: story.go (story && !e2e), x_test.go (e2e), y_plan9.go"}
	if diff := cmp.Diff(want, n.Notes()); diff != "" {
		t.Errorf("notes mismatch (-want +got):\n%s", diff)
	}
}
