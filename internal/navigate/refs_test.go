package navigate

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/inputlog"
	"github.com/podhmo/minigo/resolve"
)

// refsFiles marks the uses of a.T.Get with "// ref" and the places that
// must stay undecided with "// undecided". Every other line that spells Get
// must not be reported.
var refsFiles = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.26\n",
	"a/a.go": `package a

type T struct{ N int }

func (t *T) Get() int { return t.N }

type Other struct{}

func (Other) Get() int { return 0 }

type Getter interface{ Get() int }

type Outer struct {
	*T
	Named T
}

type Alias = T

type Box[E any] struct{ Items []E }

func (b *Box[X]) First() X { return b.Items[0] }

func New() (*T, error) { return &T{}, nil }

func Ptr[E any](e E) *E { return &e }

func Map[K comparable, V any](m map[K]V) []V { return nil }

func Last[S ~[]E, E any](s S) E { return s[len(s)-1] }

func Opaque[E any]() E { panic(0) }

var Default, _ = New()
`,
	"b/b.go": `package b

import (
	"slices"
	. "strings"

	"example.com/m/a"
)

type local struct{ get func() *a.T }

func direct(t *a.T, o a.Other, g a.Getter, l local) {
	t.Get() // ref
	o.Get()
	g.Get()
	l.get().Get() // ref
	a.Default.Get() // ref
	_ = (*a.T).Get // ref
	_ = ToUpper("Get")
}

func inferred(m map[string][]*a.T, ch chan a.T, v any, ts []a.T, o a.Outer) {
	x, err := a.New()
	x.Get() // ref
	_ = err
	for _, l := range m {
		l[0].Get() // ref
		for i := range l {
			l[i].Get() // ref
		}
	}
	for y := range ch {
		y.Get() // ref
	}
	y, ok := <-ch
	y.Get() // ref
	if t, isT := v.(*a.T); ok && isT {
		t.Get() // ref
	}
	switch t := v.(type) {
	case *a.T:
		t.Get() // ref
	case a.Other:
		t.Get()
	case *a.T2, a.Getter:
		_ = t
	}
	o.Get() // ref
	o.Named.Get() // ref
	new(a.Alias).Get() // ref
	func() a.T { return ts[0] }().Get() // ref
	{
		t := a.Other{}
		t.Get()
	}
	var t = ts[1:][0]
	t.Get() // ref
}

func generic[G a.Getter](b a.Box[*a.T], m map[int]a.T, ts []a.T, g G) {
	b.First().Get() // ref
	a.Ptr(ts[0]).Get() // ref
	a.Map(m)[0].Get() // ref
	a.Last(ts).Get() // ref
	a.Opaque[a.T]().Get() // ref
	for _, t := range slices.Backward(ts) {
		t.Get() // ref
	}
	for _, t := range slices.Collect(slices.Values(ts)) {
		t.Get() // ref
	}
	g.Get()
	missing(ts).Get() // undecided
}
`,
	"b/b_test.go": `package b_test

import "example.com/m/a"

type fake struct{ a.T }

func use(f fake) { f.Get() } // ref
`,
}

func writeModule(t *testing.T, files map[string]string) *Navigator {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n, err := New(root, resolve.BuildConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// marked lists the lines of files that end in mark, as file:line.
func marked(files map[string]string, mark string) map[string]bool {
	out := map[string]bool{}
	for name, src := range files {
		for i, line := range strings.Split(src, "\n") {
			if strings.HasSuffix(line, mark) {
				out[fmt.Sprintf("%s:%d", name, i+1)] = true
			}
		}
	}
	return out
}

func lines(refs []*Ref) map[string]bool {
	out := map[string]bool{}
	for _, r := range refs {
		out[fmt.Sprintf("%s:%d", r.File, r.Line)] = true
	}
	return out
}

func TestRefsFollowsTypes(t *testing.T) {
	n := writeModule(t, refsFiles)
	r, err := n.Refs("a.T.Get", 0)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(marked(refsFiles, "// ref"), lines(r.Refs)); diff != "" {
		t.Errorf("references mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(marked(refsFiles, "// undecided"), lines(r.Undecided)); diff != "" {
		t.Errorf("undecided mismatch (-want +got):\n%s", diff)
	}

	first := r.Refs[0]
	want := &Ref{File: "b/b.go", Line: 13, Column: 4, In: "example.com/m/b.direct", Text: "t.Get() // ref"}
	if diff := cmp.Diff(want, first); diff != "" {
		t.Errorf("first reference mismatch (-want +got):\n%s", diff)
	}
	if last := r.Refs[len(r.Refs)-1]; !last.Test {
		t.Errorf("%s:%d is not marked as a test", last.File, last.Line)
	}

	cut, err := n.Refs("a.T.Get", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(cut.Refs) != 2 || cut.Total != r.Total || r.Total != len(r.Refs) {
		t.Errorf("limit 2 gave %d of %d, want 2 of %d", len(cut.Refs), cut.Total, r.Total)
	}
}

// TestRefsNames covers what is and is not a use of a top-level name or a
// field when no selector is involved.
func TestRefsNames(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.26\n",
		"odd-name/a.go": `package a

type Name struct { // decl
	Name string
	Next *Name // type
}

func F(Name string) { // param
Name:
	for {
		Name := Name
		_ = Name
		break Name
	}
}

var list = []Name{{Name: "x"}, {"y", nil}} // type field

var byName = map[Name]*Name{{Name: "k"}: {Name: "v"}} // type field

func G(Next int) {
	m := map[string]int{"Name": 1}
	_ = m
	_ = struct{ Name int }{Name: 1}
	_ = Name{ // type
		Name: "z", // field
	}
}
`,
		"b/b.go": `package b

import . "example.com/m/odd-name"

type Embeds struct {
	Name // type
}

var x = Embeds{Name: Name{}} // type
`,
		"c/c.go": `package c

import "example.com/m/odd-name"

var x a.Name // type

var y = x.Name // field
`,
	}
	n := writeModule(t, files)
	with := func(mark string) map[string]bool {
		out := marked(files, "// "+mark)
		for l := range marked(files, "// type field") {
			out[l] = true
		}
		return out
	}
	for symbol, mark := range map[string]string{
		"example.com/m/odd-name.Name":      "type",
		"example.com/m/odd-name.Name.Name": "field",
	} {
		r, err := n.Refs(symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(with(mark), lines(r.Refs)); diff != "" {
			t.Errorf("Refs(%s) mismatch (-want +got):\n%s", symbol, diff)
		}
		if len(r.Undecided) > 0 {
			t.Errorf("Refs(%s): undecided %v", symbol, lines(r.Undecided))
		}
	}
}

// TestRefsBrokenCode: code that does not compile still answers, and does
// not crash or hang the search.
func TestRefsBrokenCode(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.26\n",
		"a.go": `package m

type T struct{}

func (T) FindMe() {}

type Cycle[P any] = Cycle[P]

type Self = Self

func use(t T, c Cycle[int], s Self) {
	t.FindMe() // ref
	c.FindMe() // undecided
	s.FindMe() // undecided
	type Loop struct{ *Loop }
	var l Loop
	l.FindMe() // undecided
}
`,
		"b.go": `package m

func () FindMe() {}

func before(t T) {
	t.FindMe() // ref
}

FindMe()

var after = T{}.FindMe // ref
`,
	}
	n := writeModule(t, files)
	r, err := n.Refs("T.FindMe", 0)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(marked(files, "// ref"), lines(r.Refs)); diff != "" {
		t.Errorf("references mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(marked(files, "// undecided"), lines(r.Undecided)); diff != "" {
		t.Errorf("undecided mismatch (-want +got):\n%s", diff)
	}
	if notes := strings.Join(n.Notes(), "\n"); !strings.Contains(notes, "b.go: syntax error") {
		t.Errorf("notes do not mention the syntax error: %q", notes)
	}
}

// TestRefsStaticType covers a variable that := assigns to again, and type
// aliases that reorder or fix the arguments of a generic type.
func TestRefsStaticType(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.26\n",
		"a.go": `package m

type I interface{ M() }

type L struct{}

func (L) M() {}

type R struct{}

func (R) M() {}

type Pair[A, B any] struct {
	X A
	Y B
}

type Flip[A, B any] = Pair[B, A]

type WithL[A any] = Flip[A, L]

func open() (L, error) { return L{}, nil }

func f(param I, p Flip[L, R], q WithL[R]) {
	var i I
	i, err := open()
	i.M()
	param, err2 := open()
	param.M()
	if i, err := open(); err != nil {
		i.M() // ref
	}
	{
		i, _ := open()
		i.M() // ref
	}
	_, _ = err, err2
	p.X.M()
	p.Y.M() // ref
	q.X.M() // ref
	q.Y.M()
}
`,
	}
	r, err := writeModule(t, files).Refs("L.M", 0)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(marked(files, "// ref"), lines(r.Refs)); diff != "" {
		t.Errorf("references mismatch (-want +got):\n%s", diff)
	}
	if len(r.Undecided) > 0 {
		t.Errorf("undecided %v", lines(r.Undecided))
	}
}

// TestDefInDependencyTests: following types reads a dependency without its
// tests, which must not hide them from a later question.
func TestDefInDependencyTests(t *testing.T) {
	n := writeModule(t, refsFiles)
	if _, err := n.Refs("a.T.Get", 0); err != nil {
		t.Fatal(err)
	}
	if n.dirs[filepath.Join(n.ctx.GOROOT, "src", "slices")] == nil {
		t.Fatal("slices was not read while following types")
	}
	if _, err := n.Def("slices_test.ExampleSortFunc_multiField"); err != nil {
		t.Error(err)
	}
}

func TestRefsOfDependency(t *testing.T) {
	n := writeModule(t, refsFiles)
	r, err := n.Refs("slices.Values", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Refs) != 1 {
		t.Errorf("got %d references to slices.Values, want 1", len(r.Refs))
	}
}

// TestRefsAfterFailedScan: when the module cannot be read completely, every
// search says so, not only the first.
func TestRefsAfterFailedScan(t *testing.T) {
	n := writeModule(t, refsFiles)
	if err := os.Symlink("nowhere", filepath.Join(n.cwd, "b", "gone.go")); err != nil {
		t.Skip(err)
	}
	for range 2 {
		if _, err := n.Refs("example.com/m/a.T.Get", 0); err == nil {
			t.Fatal("no error for a file that cannot be read")
		}
	}
}

// TestAllowedRoots: nothing outside the allowed roots is opened, whether it
// is the module's go.mod, a dependency or a file behind a link.
func TestAllowedRoots(t *testing.T) {
	n := writeModule(t, refsFiles)
	inner := filepath.Join(n.cwd, "a")
	if err := os.WriteFile(filepath.Join(n.cwd, "go.mod"), []byte("module (broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := New(inner, resolve.BuildConfig{AllowedRoots: []string{inner}})
	if err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
		t.Errorf("New below the module root: error %v", err)
	}

	n = writeModule(t, refsFiles)
	secret := filepath.Join(t.TempDir(), "secret.go")
	if err := os.WriteFile(secret, []byte("//go:build never\n\npackage b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(n.cwd, "b", "link.go")); err != nil {
		t.Skip(err)
	}
	n, err = New(n.cwd, resolve.BuildConfig{AllowedRoots: []string{n.cwd}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Refs("example.com/m/a.T.Get", 0); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
		t.Errorf("a linked file outside: error %v", err)
	}
	if notes := n.Notes(); len(notes) > 0 {
		t.Errorf("notes tell about a file that is not allowed: %q", notes)
	}
}

// pathLog is locked: files are read concurrently.
type pathLog struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (p *pathLog) Path(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths[path] = true
}
func (p *pathLog) Tree(string)            {}
func (p *pathLog) Embed(string, []string) {}
func (p *pathLog) Env(string)             {}
func (p *pathLog) Environ()               {}
func (p *pathLog) Unknown(string)         {}

// TestInputLog: a file its build constraint excludes is an input too, for
// the constraint may change.
func TestInputLog(t *testing.T) {
	n := writeModule(t, refsFiles)
	name := filepath.Join(n.cwd, "b", "excluded.go")
	if err := os.WriteFile(name, []byte("//go:build never\n\npackage b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := &pathLog{paths: map[string]bool{}}
	inputlog.Set(log)
	defer inputlog.Set(nil)
	if _, err := n.Refs("example.com/m/a.T.Get", 0); err != nil {
		t.Fatal(err)
	}
	if !log.paths[name] {
		t.Errorf("%s is not logged", name)
	}
	// A constraint leaves a file out of its package, not out of an outline
	// that names it.
	if fs, err := n.Outline(name); err != nil || len(fs) != 1 {
		t.Errorf("outline of an excluded file: %v, error %v", fs, err)
	}
}

// TestDanglingOtherPlatform: a file whose name excludes it is not opened.
func TestDanglingOtherPlatform(t *testing.T) {
	n := writeModule(t, refsFiles)
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	if err := os.Symlink("missing.go", filepath.Join(n.cwd, "b", "gen_"+other+".go")); err != nil {
		t.Skip(err)
	}
	if _, err := n.Refs("example.com/m/a.T.Get", 0); err != nil {
		t.Error(err)
	}
}

// TestIn: a dependency is searched under its own import path, and its
// imports resolve as the current module does, not as its go.mod says.
func TestIn(t *testing.T) {
	files := map[string]string{
		"go.mod":               "module example.com/m\n\ngo 1.27\n\nrequire (\n\texample.com/dep v1.0.0\n\texample.com/low v1.0.0\n)\n\nreplace (\n\texample.com/dep => ./third/dep\n\texample.com/low => ./third/low\n)\n",
		"m.go":                 "package m\n\nimport \"example.com/dep\"\n\nfunc F() { dep.New().Get() }\n",
		"sub/s.go":             "package sub\n\nimport \"example.com/dep\"\n\nfunc G() { dep.New() }\n",
		"third/dep/go.mod":     "module example.com/dep\n\ngo 1.27\n\nrequire example.com/low v0.9.0\n",
		"third/dep/dep.go":     "package dep\n\nimport \"example.com/low\"\n\nfunc New() *low.T { return nil }\n\nfunc use() { New().Get() }\n",
		"third/dep/inner/i.go": "package inner\n\nimport \"example.com/dep\"\n\ntype I interface{ Get() }\n\ntype Impl struct{}\n\nfunc (Impl) Get() { dep.New() }\n",
		"third/low/go.mod":     "module example.com/low\n\ngo 1.27\n",
		"third/low/low.go":     "package low\n\ntype T struct{}\n\nfunc (*T) Get() {}\n",
	}
	in := func(ref string) *Navigator {
		n := writeModule(t, files)
		if err := n.In(ref); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tc := range []struct {
		in, symbol string
		want       []string
	}{
		{"example.com/dep", "example.com/low.T.Get", []string{"third/dep/dep.go:7"}},
		{"example.com/dep", "New", []string{"third/dep/dep.go:7", "third/dep/inner/i.go:9"}},
		{"example.com/dep/inner", "example.com/dep.New", []string{"third/dep/inner/i.go:9"}},
		{"./sub", "example.com/dep.New", []string{"sub/s.go:5"}},
		{".", "example.com/dep.New", []string{"m.go:5", "sub/s.go:5"}},
	} {
		r, err := in(tc.in).Refs(tc.symbol, 0)
		if err != nil {
			t.Errorf("--in %s: %v", tc.in, err)
			continue
		}
		var got []string
		for _, ref := range r.Refs {
			got = append(got, fmt.Sprintf("%s:%d", ref.File, ref.Line))
		}
		if diff := cmp.Diff(tc.want, got); diff != "" || len(r.Undecided) > 0 {
			t.Errorf("--in %s: refs %s mismatch (-want +got):\n%s\nundecided: %v", tc.in, tc.symbol, diff, r.Undecided)
		}
	}
	impls, err := in("example.com/dep").Impl("inner.I", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(impls.Types) != 1 || impls.Types[0].Symbol != "example.com/dep/inner.Impl" {
		t.Errorf("impl inside a dependency: %v", impls.Types)
	}
	if _, err := in("./sub").Refs("Nope", 0); err == nil || !strings.Contains(err.Error(), "symbols --in ./sub Nope") {
		t.Errorf("an unknown symbol: error %v", err)
	}
	n := writeModule(t, files)
	for _, ref := range []string{"./third/dep", "./m.go", "./none", "example.com/none"} {
		if err := n.In(ref); err == nil {
			t.Errorf("--in %s: no error", ref)
		}
	}
}

// TestInStandardLibrary: net/http uses the standard library's own copy of
// httpguts, not the one the module requires.
func TestInStandardLibrary(t *testing.T) {
	files := map[string]string{
		"go.mod":                    "module example.com/m\n\ngo 1.27\n\nrequire golang.org/x/net v1.0.0\n\nreplace golang.org/x/net => ./net\n",
		"net/go.mod":                "module golang.org/x/net\n\ngo 1.27\n",
		"net/http/httpguts/guts.go": "package httpguts\n\nfunc ValidHeaderFieldName(v string) bool { return false }\n",
	}
	for _, tc := range []struct {
		symbol string
		found  bool
	}{
		{"golang.org/x/net/http/httpguts.ValidHeaderFieldName", false},
		{"vendor/golang.org/x/net/http/httpguts.ValidHeaderFieldName", true},
	} {
		n := writeModule(t, files)
		if err := n.In("net/http"); err != nil {
			t.Fatal(err)
		}
		r, err := n.Refs(tc.symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		if (r.Total > 0) != tc.found {
			t.Errorf("%s: %d references in net/http, want some: %v", tc.symbol, r.Total, tc.found)
		}
	}
}

// TestRefsAlike: refs on a method names the methods that a change of its
// signature may have to change too, but whose uses are not in the answer.
func TestRefsAlike(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.26\n",
		"a.go": `package m

type Store struct{}

func (*Store) Set(id int) error { return nil }

func (*Store) List(ws int) {}

type Scoped struct{ s *Store }

func (c Scoped) Set(id int) error { return c.s.Set(id) }

func (c Scoped) List() {}

type Setter interface{ Set(id int) error } // Store implements it

type More interface { // Store does not
	Set(int) error
	List()
}

type Part interface{ Set(id int) error }

type Whole interface {
	Part
	List()
}

type Generic[T any] struct{}

func (Generic[E]) Set(id E) error { return nil }

type OtherSignature struct{}

func (OtherSignature) Set(id string) error { return nil }

type FuncField struct{ Set func(id int) error }

type Hash struct{}

func (Hash) Sum(b [16]byte) {}

type SameLength struct{}

func (SameLength) Sum(b [0x10]byte) {}

type OtherLength struct{}

func (OtherLength) Sum(b [0x16]byte) {}

func Set(id int) error { return nil }

func use(s Setter, w Whole) {
	s.Set(1)
	w.Set(1)
}
`,
	}
	n := writeModule(t, files)
	for symbol, want := range map[string][]string{
		// Part is implemented, but the call through Whole is not covered.
		"Store.Set":  {"Scoped.Set", "More.Set", "Part.Set", "Generic.Set"},
		"Setter.Set": {"Store.Set", "Scoped.Set", "More.Set", "Part.Set", "Generic.Set"},
		"Store.List": nil,
		"Hash.Sum":   {"SameLength.Sum"},
		"Set":        nil,
	} {
		r, err := n.Refs(symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range r.Alike {
			got = append(got, strings.TrimPrefix(d.Symbol, "example.com/m."))
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Refs(%s).Alike mismatch (-want +got):\n%s", symbol, diff)
		}
	}
}
