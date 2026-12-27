package navigate

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/resolve"
)

var unionFiles = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.26\n",
	"a/a.go": `package a

type T struct{}

func (T) Get() int { return 0 }

type Getter interface{ Get() int }

func Plain(t T, g Getter) { t.Get(); t.Get(); g.Get() }

func Late() { made().Get() }
`,
	"a/made.go":  "//go:build !story\n\npackage a\n\nfunc made() T { return T{} }\n",
	"a/story.go": "//go:build story\n\npackage a\n\nfunc made() Getter { return T{} }\n\ntype Story struct{}\n\nfunc (*Story) Get() int { return T{}.Get() }\n\ntype Dup struct{}\n",
	"a/ptr.go":   "//go:build !story\n\npackage a\n\ntype Dup struct{}\n",
	"b/e2e.go":   "//go:build e2e\n\npackage b\n\nimport \"example.com/m/a\"\n\ntype Dup struct{}\n\nfunc use(v a.T) { v.Get(); later().Get() }\n",
	"b/later.go": "//go:build e2e && story\n\npackage b\n\nimport \"example.com/m/a\"\n\nfunc later() a.T { return a.T{} }\n",
}

// union returns a Navigator for each set of tags, over files.
func union(t *testing.T, files map[string]string, sets ...string) Union {
	t.Helper()
	first := writeModule(t, files)
	var u Union
	for _, tags := range sets {
		n, err := New(first.cwd, resolve.BuildConfig{Tags: strings.Fields(tags)})
		if err != nil {
			t.Fatal(err)
		}
		u = append(u, n)
	}
	return u
}

func places(refs []*Ref) []string {
	var out []string
	for _, r := range refs {
		out = append(out, fmt.Sprintf("%s:%d:%d", r.File, r.Line, r.Column))
	}
	return out
}

func TestUnionRefs(t *testing.T) {
	u := union(t, unionFiles, "", "story", "e2e", "e2e story")
	got, err := u.Refs("T.Get", 0)
	if err != nil {
		t.Fatal(err)
	}
	// a.go:11 is a call through Getter with story only. later() has no
	// declaration without it.
	want := []string{"a/a.go:9:31", "a/a.go:9:40", "a/a.go:11:22", "a/story.go:9:38", "b/e2e.go:9:21", "b/e2e.go:9:36"}
	if diff := cmp.Diff(want, places(got.Refs)); diff != "" {
		t.Errorf("refs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"a/a.go:9:49"}, places(got.Via)); diff != "" {
		t.Errorf("via mismatch (-want +got):\n%s", diff)
	}
	if len(got.Undecided) > 0 {
		t.Errorf("undecided: %v", places(got.Undecided))
	}
	if diff := cmp.Diff([]string{"example.com/m/a.Story.Get"}, names(got.Alike)); diff != "" {
		t.Errorf("alike mismatch (-want +got):\n%s", diff)
	}
	if notes := u.Notes(); len(notes) > 0 {
		t.Errorf("notes: %q", notes)
	}

	got, err = u.Refs("T.Get", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Refs) != 2 || got.Total != 6 {
		t.Errorf("limit 2 keeps %d of %d, want 2 of 6", len(got.Refs), got.Total)
	}
}

func TestUnionNotes(t *testing.T) {
	u := union(t, unionFiles, "", "story")
	got, err := u.Refs("T.Get", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 4 {
		t.Errorf("total = %d, want 4", got.Total)
	}
	want := []string{"2 file(s) not read because of build constraints: b/e2e.go (e2e), b/later.go (e2e && story)"}
	if diff := cmp.Diff(want, u.Notes()); diff != "" {
		t.Errorf("notes mismatch (-want +got):\n%s", diff)
	}
}

func TestUnionSymbol(t *testing.T) {
	u := union(t, unionFiles, "", "story", "e2e")
	// Declared in one build only.
	got, err := u.Refs("Story.Get", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Symbol != "example.com/m/a.Story.Get" {
		t.Errorf("symbol = %s", got.Symbol)
	}
	// One symbol without e2e, two with it.
	_, err = u.Refs("Dup", 0)
	ambiguous, ok := errors.AsType[*AmbiguousError](err)
	if !ok {
		t.Fatalf("Refs(Dup): %v, want an AmbiguousError", err)
	}
	want := []string{"example.com/m/a.Dup", "example.com/m/a.Dup", "example.com/m/b.Dup"}
	if diff := cmp.Diff(want, names(ambiguous.Candidates)); diff != "" {
		t.Errorf("candidates mismatch (-want +got):\n%s", diff)
	}
	if _, err := u.Refs("Nothing", 0); err == nil || !strings.Contains(err.Error(), "no symbol Nothing") {
		t.Errorf("Refs(Nothing): %v", err)
	}
}

func TestUnionImpl(t *testing.T) {
	got, err := union(t, unionFiles, "", "story").Impl("Getter", 0)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, i := range got.Types {
		types = append(types, fmt.Sprint(i.Symbol, " ", i.Pointer))
	}
	if diff := cmp.Diff([]string{"example.com/m/a.T false", "example.com/m/a.Story true"}, types); diff != "" {
		t.Errorf("types mismatch (-want +got):\n%s", diff)
	}
}

func TestUnionSymbols(t *testing.T) {
	got, total, err := union(t, unionFiles, "", "story").Symbols("st", 1)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"example.com/m/a.Story"}, names(got)); diff != "" || total != 2 {
		t.Errorf("total %d, want 2; mismatch (-want +got):\n%s", total, diff)
	}
	// The exact name comes first, and each declaration once.
	got, _, err = union(t, unionFiles, "", "story").Symbols("get", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.com/m/a.T.Get", "example.com/m/a.Getter.Get", "example.com/m/a.Story.Get", "example.com/m/a.Getter"}
	if diff := cmp.Diff(want, names(got)); diff != "" {
		t.Errorf("symbols mismatch (-want +got):\n%s", diff)
	}
}

func names(ds []*Decl) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Symbol)
	}
	return out
}

// TestUnionImplVariants: the symbol is an interface in one build only.
func TestUnionImplVariants(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module example.com/m\n\ngo 1.26\n",
		"t.go":     "package m\n\ntype T struct{}\n\nfunc (T) Get() int { return 0 }\n",
		"iface.go": "//go:build !story\n\npackage m\n\ntype Getter interface{ Get() int }\n",
		"story.go": "//go:build story\n\npackage m\n\ntype Getter struct{}\n",
	}
	for _, u := range []Union{union(t, files, "", "story"), union(t, files, "story", "")} {
		got, err := u.Impl("Getter", 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Types) != 1 || got.Types[0].Symbol != "example.com/m.T" {
			t.Errorf("types: %v", got.Types)
		}
		want := []string{"one build is left out: example.com/m.Getter: not an interface"}
		if diff := cmp.Diff(want, u.Notes()); diff != "" {
			t.Errorf("notes mismatch (-want +got):\n%s", diff)
		}
	}
	if _, err := union(t, files, "story", "story x").Impl("Getter", 0); err == nil || !strings.Contains(err.Error(), "not an interface") {
		t.Errorf("no build has the interface: %v", err)
	}
}

func TestUnionDef(t *testing.T) {
	u := union(t, unionFiles, "", "story")
	for _, tc := range []struct {
		symbol string
		want   []string // the first line of each source
	}{
		{"T.Get", []string{"a/a.go: func (T) Get() int { return 0 }"}},
		{"Story", []string{"a/story.go: type Story struct{}"}},
		{"made", []string{"a/made.go: func made() T { return T{} }", "a/story.go: func made() Getter { return T{} }"}},
	} {
		ds, err := u.Def(tc.symbol)
		if err != nil {
			t.Errorf("Def(%s): %v", tc.symbol, err)
			continue
		}
		var got []string
		for _, d := range ds {
			got = append(got, d.File+": "+d.Source)
		}
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("Def(%s) mismatch (-want +got):\n%s", tc.symbol, diff)
		}
	}
	_, err := union(t, unionFiles, "", "e2e").Def("Dup")
	if _, ok := errors.AsType[*AmbiguousError](err); !ok {
		t.Errorf("Def(Dup): %v, want an AmbiguousError", err)
	}
}
