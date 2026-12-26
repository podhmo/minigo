package storybook_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/x/storybook"
)

func writeFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, src)
	}
	return dir
}

// storyPackage writes the fixture most tests need — go.mod, an
// always-built app.go, and storySrc wrapped in the //go:build story
// header — plus any extra or overriding files.
func storyPackage(t *testing.T, storySrc string, extra map[string]string) string {
	t.Helper()
	files := map[string]string{
		"go.mod": "module x\n\ngo 1.26\n",
		"app.go": "package app\n",
	}
	if storySrc != "" {
		files["story.go"] = "//go:build story\n\npackage app\n\n" + storySrc + "\n"
	}
	for name, src := range extra {
		files[name] = src
	}
	return writePackage(t, files)
}

func discoverStoriesByName(t *testing.T, dir string) map[string]storybook.Story {
	t.Helper()
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]storybook.Story{}
	for _, s := range stories {
		byName[s.Name] = s
	}
	return byName
}

func TestDiscover(t *testing.T) {
	dir := writePackage(t, map[string]string{
		"go.mod": "module x\n\ngo 1.26\n",
		"app.go": "package app\n",
		"story.go": `//go:build story

package app

import "net/http"

// StoryB renders b.
func StoryB() { RenderB() }

// StoryA renders a.
func StoryA() { RenderA() }

// StoryHttpC drives the handler.
func StoryHttpC(w http.ResponseWriter, r *http.Request) { serve() }

func RenderA()  {}
func RenderB()  {}
func serve()    {}
func notStory() {}
`,
		// an untagged file is not scanned — its Story funcs do not
		// exist for discovery.
		"other.go": "package app\n\nfunc StoryOther() {}\n",
		// test files are never scanned.
		"app_test.go": "package app\n\nfunc StoryInTest() {}\n",
	})
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	// sorted by name; only the tagged file's exported Story funcs.
	names := make([]string, 0, len(stories))
	for _, s := range stories {
		names = append(names, s.Name)
	}
	if diff := cmp.Diff([]string{"StoryA", "StoryB", "StoryHttpC"}, names); diff != "" {
		t.Errorf("stories (-want +got):\n%s", diff)
	}
	for _, s := range stories {
		if s.Doc == "" || !strings.HasPrefix(s.Pos, filepath.Join(dir, "story.go")) {
			t.Errorf("missing doc or position: %+v", s)
		}
	}
	byName := map[string]storybook.Story{}
	for _, s := range stories {
		byName[s.Name] = s
	}
	if byName["StoryA"].IsHTTP() || byName["StoryB"].IsHTTP() || !byName["StoryHttpC"].IsHTTP() {
		t.Errorf("kinds: %+v", stories)
	}
	if diff := cmp.Diff(map[string]string{
		"StoryA":     "RenderA",
		"StoryB":     "RenderB",
		"StoryHttpC": "",
	}, map[string]string{
		"StoryA":     byName["StoryA"].Group,
		"StoryB":     byName["StoryB"].Group,
		"StoryHttpC": byName["StoryHttpC"].Group,
	}); diff != "" {
		t.Errorf("groups (-want +got):\n%s", diff)
	}
}

// A story-prefixed func whose signature fits neither shape fails
// discovery instead of being silently skipped — a typo'd signature
// must not drop the story.

func TestRenderGeneratedFixture(t *testing.T) {
	dir := storyPackage(t, `import (
	"fmt"
	"html/template"
	"github.com/podhmo/minigo/x/storybook/fixture"
)

type Inner struct{ Enabled bool }
type Label string
type Pair [2]string
type Pair2 Pair
type Base struct{ Text string }
type Defined Base
type PtrMap[K comparable, V any] map[K]V
type DerivedMap PtrMap[*[]int, int]
type MidMap[K comparable, V any] PtrMap[K, V]
type FinalMap MidMap[string, int]
type View struct {
	Name Label
	Count int
	Tags []string
	Inner *Inner
	Scores map[string]int
	Badge template.HTML
	Pair Pair
	Defined Defined
	PtrScores map[*Inner]int
	SlicePtrScores map[*[]int]int
	Pair2 Pair2
	DM DerivedMap
	FM FinalMap
	Next *View
}

func StoryGenerated() {
	v := fixture.Minimal[View]()
	fmt.Printf("%s/%d/%d/%t/%t/%d/%d/%s/%s/%t/%s/%d/%d/%s/%d/%s/%d", v.Name, v.Count, len(v.Tags), v.Tags[0] != "", v.Inner.Enabled, len(v.Scores), v.Scores["x"], v.Badge, v.Pair[1], v.Next == nil, v.Defined.Text, len(v.PtrScores), len(v.SlicePtrScores), v.Pair2[1], len(v.DM), copyProbe(v.Pair2), v.FM["x"])
}

func copyProbe(p Pair2) string { q := p; q[0] = "changed"; return p[0] }

func StoryGeneratedLong() {
	v := fixture.LongText[View]()
	fmt.Print(len(v.Name) > 40)
}
`, nil)
	b := &storybook.Book{Dir: dir, Tag: "story"}
	page, err := b.Render(t.Context(), "StoryGenerated")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("x/1/1/true/true/1/1/x/x/true/x/1/1/x/1/x/1", string(page.Body)); diff != "" {
		t.Fatalf("generated fixture output (-want +got):\n%s", diff)
	}
	page, err = b.Render(t.Context(), "StoryGeneratedLong")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("true", string(page.Body)); diff != "" {
		t.Fatalf("generated long-text output (-want +got):\n%s", diff)
	}
}

func TestRenderGeneratedFixtureDerivedShapes(t *testing.T) {
	dir := storyPackage(t, `import (
	"fmt"
	"github.com/podhmo/minigo/x/storybook/fixture"
)

type Strings []string
type Strings2 Strings
type Strings3 Strings2
type IntPtr *int
type IntPtr2 IntPtr
type IntPtr3 IntPtr2
type Pair [2]string
type Pair2 Pair
type N1 struct{ S string }
type N2 struct{ F N1 }
type N3 struct{ F N2 }
type N4 struct{ F N3 }
type N5 struct{ F N4 }
type N6 struct{ F N5 }
type N7 struct{ F N6 }
type Tree struct {
	Children []Tree
	ByName   map[string]Tree
}

func StoryDerivedShapes() {
	ss := fixture.Minimal[Strings3]()
	ip := fixture.Minimal[IntPtr3]()
	var p Pair2 = fixture.Minimal[Pair2]()
	q := p
	q[0] = "changed"
	var a [2]string = p
	var asany any = a
	_, asserts := asany.([2]string)
	a[0] = "changed"
	lit := Pair2{"x", "x"}
	ai := any(lit)
	lit[0] = "changed"
	eq := any(p) == ai
	_, backok := ai.(Pair2)
	plain := Pair2{"x", "x"}
	var unnamed [2]string = plain
	var uany any = unnamed
	_, uok := uany.([2]string)
	c := fixture.Minimal[complex128]()
	deep := fixture.Minimal[N7]()
	tree := fixture.Minimal[Tree]()
	fmt.Printf("%s/%d/%s/%t/%t/%t/%t/%t/%t/%d/%d", ss[0], *ip, p[0], real(c) != 0, deep.F.F.F.F.F.F.S != "", asserts, eq, backok, uok, len(tree.Children), len(tree.ByName))
}
`, nil)
	b := &storybook.Book{Dir: dir, Tag: "story"}
	page, err := b.Render(t.Context(), "StoryDerivedShapes")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("x/1/x/true/true/true/true/true/true/1/1", string(page.Body)); diff != "" {
		t.Fatalf("derived fixture output (-want +got):\n%s", diff)
	}
}

func TestRenderGeneratedFixtureCrossPackageArrayLen(t *testing.T) {
	dir := storyPackage(t, `import (
	"fmt"
	"x/model"
	"github.com/podhmo/minigo/x/storybook/fixture"
)

const N = 1

type Pair model.Pair
type Pair2 model.Pair2
type Pair3 model.Pair3
type Pair4 model.Pair4
type Pair5 model.Pair5
type Pair6 model.Pair6
type Pair7 model.Pair7

func StoryCrossPackageArrayLen() {
	p := fixture.Minimal[Pair]()
	q := fixture.Minimal[Pair2]()
	r := fixture.Minimal[Pair3]()
	s := fixture.Minimal[Pair4]()
	u := fixture.Minimal[Pair5]()
	v := fixture.Minimal[Pair6]()
	w := fixture.Minimal[Pair7]()
	fmt.Printf("%d/%d/%d/%d/%d/%d/%d/%s", len(p), len(q), len(r), len(s), len(u), len(v), len(w), p[2])
}
`, map[string]string{
		"model/model.go": `package model

import (
	. "x/dotconsts"
	"x/sizes"
)

type Pair [sizes.N]string
type Pair2 [sizes.M]string
type Pair3 [int(^uint8(252))]string
type Pair4 [int(real(sizes.C) + 0)]string
type Pair5 [D]string
type Pair6 [len(sizes.A)]string
type Pair7 [len(*sizes.P)]string
`,
		"dotconsts/dotconsts.go": `package dotconsts

import "fmt"

const D = 3

func init() { fmt.Println("dotconsts init") }
`,
		"dep/dep.go": `package dep

import "fmt"

const Z = 3

func init() { fmt.Println("dep init") }
`,
		"sizes/sizes.go": `package sizes

import (
	"fmt"
	"x/dep"
)

const U = int(dep.Z)

const C = 3 + 0i

const N = int(real(C))

const G = float32(2.99999999 + 0i)
const M = int(G)

func makeArray() [3]string { return [3]string{} }

var A = makeArray()
var P = &[3]string{}

func init() { fmt.Println("sizes init") }
`,
	})
	b := &storybook.Book{Dir: dir, Tag: "story"}
	page, err := b.Render(t.Context(), "StoryCrossPackageArrayLen")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("3/3/3/3/3/3/3/x", string(page.Body)); diff != "" {
		t.Fatalf("cross-package array fixture output (-want +got):\n%s", diff)
	}
}

func TestCheckUsesSetupBindings(t *testing.T) {
	dir := storyPackage(t, `import (
	"fmt"
	_ "example.com/driver"
)

func StoryOK() { fmt.Print("ok") }
`, nil)
	setupRan := false
	b := &storybook.Book{Dir: dir, Tag: "story", Setup: func(e *minigo.Engine) error {
		setupRan = true
		e.Bind("example.com/driver", nil)
		return nil
	}}
	if err := b.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !setupRan {
		t.Error("Setup did not run")
	}
}

func TestCheckReportsEveryFailure(t *testing.T) {
	dir := storyPackage(t, `import "net/http"

func StoryBroken() { panic("boom") }

func StoryHttpError(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }

func StoryHttpNotFound(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
`, nil)
	err := (&storybook.Book{Dir: dir, Tag: "story"}).Check(t.Context())
	if err == nil {
		t.Fatal("want render-check failure")
	}
	msg := err.Error()
	for _, want := range []string{"StoryBroken", "StoryHttpError", "unexpected status 500"} {
		if !strings.Contains(msg, want) {
			t.Errorf("check error missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "StoryHttpNotFound") {
		t.Errorf("4xx stories are intentional states, not check failures:\n%s", msg)
	}
}

// Discovery selects files by the rules of the engine, which sets purego.
func TestDiscoverPurego(t *testing.T) {
	dir := writePackage(t, map[string]string{
		"go.mod":  "module x\n\ngo 1.26\n",
		"app.go":  "package app\n",
		"asm.go":  "//go:build story && !purego\n\npackage app\n\nfunc StoryAsm() {}\n",
		"pure.go": "//go:build story && purego\n\npackage app\n\nfunc StoryPure() {}\n",
	})
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	if len(stories) != 1 || stories[0].Name != "StoryPure" {
		t.Errorf("stories = %+v, want only StoryPure", stories)
	}
}

func TestDiscoverRejectsBadShape(t *testing.T) {
	for _, tc := range []struct {
		decl, want string
	}{
		{"func StoryX(w http.ResponseWriter, r *http.Request) {}", "StoryX must be func()"},
		{"func StoryX() string { return \"\" }", "StoryX must be func()"},
		{"func StoryX[T any]() {}", "StoryX must be func()"},
		{"func StoryHttpX() {}", "StoryHttpX must be func(http.ResponseWriter, *http.Request)"},
		{"func StoryHttpX(w, extra http.ResponseWriter, r *http.Request) {}", "StoryHttpX must be func(http.ResponseWriter, *http.Request)"},
		{"func StoryHttpX(w http.ResponseWriter, r *http.Request) error { return nil }", "StoryHttpX must be func(http.ResponseWriter, *http.Request)"},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			dir := storyPackage(t, "import \"net/http\"\n\n"+tc.decl, nil)
			_, err := storybook.Discover(dir, "story")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want invalid signature error %q, got %v", tc.want, err)
			}
		})
	}
}

// Only print stories group. A handler story calling an unqualified
// helper must not end up pointing an index at a grid that cannot
// frame it.
func TestHTTPStoryStaysUngrouped(t *testing.T) {
	dir := storyPackage(t, `import "net/http"

func StoryHttpX(w http.ResponseWriter, r *http.Request) { helper() }
func helper() {}
`, nil)
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("", stories[0].Group); diff != "" {
		t.Errorf("http story group (-want +got):\n%s", diff)
	}
}

// A //storybook:rendergroup doc marker overrides the last-call heuristic, so
// a story that must end on a helper can still name its render function.
func TestDiscoverGroupMarker(t *testing.T) {
	dir := storyPackage(t, `// StoryMarked renders a but must end on a helper.
//
//storybook:rendergroup RenderA
func StoryMarked() { RenderA(); helper() }

// StoryPlain relies on the heuristic.
func StoryPlain() { RenderB() }

func RenderA() {}
func RenderB() {}
func helper()  {}
`, nil)
	byName := discoverStoriesByName(t, dir)
	if diff := cmp.Diff("RenderA", byName["StoryMarked"].Group); diff != "" {
		t.Errorf("marked group (-want +got):\n%s", diff)
	}
	if byName["StoryMarked"].GroupInferred {
		t.Error("marked group must not report GroupInferred")
	}
	if diff := cmp.Diff("RenderB", byName["StoryPlain"].Group); diff != "" {
		t.Errorf("heuristic keeps the last call (-want +got):\n%s", diff)
	}
	// The heuristic result is flagged so consumers can distinguish a
	// declared group from a stolen one.
	if !byName["StoryPlain"].GroupInferred {
		t.Error("heuristic group should report GroupInferred")
	}
}

// Category and gallery markers are display metadata only: they apply to
// print and handler stories without changing the shape or grouping rules.
func TestDiscoverCategoryAndGalleryMarkers(t *testing.T) {
	dir := storyPackage(t, `import "net/http"

// StoryA renders a representative state.
//
//storybook:category issue pages
//storybook:gallery
//storybook:rendergroup RenderA
func StoryA() { RenderA() }

// StoryB renders an edge case.
//
//storybook:category issue pages
func StoryB() { RenderA() }

// StoryHttpC drives the handler.
//
//storybook:category http
//storybook:gallery
func StoryHttpC(w http.ResponseWriter, r *http.Request) {}

func RenderA() {}
`, nil)
	byName := discoverStoriesByName(t, dir)
	if diff := cmp.Diff(map[string]string{
		"StoryA":     "issue pages",
		"StoryB":     "issue pages",
		"StoryHttpC": "http",
	}, map[string]string{
		"StoryA":     byName["StoryA"].Category,
		"StoryB":     byName["StoryB"].Category,
		"StoryHttpC": byName["StoryHttpC"].Category,
	}); diff != "" {
		t.Errorf("categories (-want +got):\n%s", diff)
	}
	if !byName["StoryA"].Gallery || byName["StoryB"].Gallery || !byName["StoryHttpC"].Gallery {
		t.Errorf("gallery flags: %+v", byName)
	}
}

func TestDiscoverRejectsMalformedMarkers(t *testing.T) {
	for _, tc := range []struct {
		name, marker, want string
	}{
		{"empty category", "//storybook:category", "category needs a navigation category name"},
		{"empty rendergroup", "//storybook:rendergroup", "rendergroup needs a render function name"},
		{"gallery argument", "//storybook:gallery yes", "gallery takes no arguments"},
		{"duplicate category", "//storybook:category a\n//storybook:category b", "category is duplicated"},
		{"duplicate rendergroup", "//storybook:rendergroup a\n//storybook:rendergroup b", "rendergroup is duplicated"},
		{"duplicate gallery", "//storybook:gallery\n//storybook:gallery", "gallery is duplicated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := storyPackage(t, tc.marker+"\nfunc StoryX() {}\n", nil)
			_, err := storybook.Discover(dir, "story")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want marker error %q, got %v", tc.want, err)
			}
		})
	}
}

// A marker on a handler story has no grid to group into — an explicit
// marker must not sit there silently doing nothing.
func TestDiscoverGroupMarkerOnHTTPStory(t *testing.T) {
	dir := storyPackage(t, `import "net/http"

//storybook:rendergroup RenderA
func StoryHttpX(w http.ResponseWriter, r *http.Request) {}
`, nil)
	_, err := storybook.Discover(dir, "story")
	if err == nil || !strings.Contains(err.Error(), "storybook:rendergroup") {
		t.Fatalf("want marker-on-handler error, got %v", err)
	}
}

// Files the plain build already selects are not story files, even when
// they name StoryXxx — discovery only counts what the tag brings in,
// and the skipped funcs are reported so a missing //go:build line
// surfaces instead of failing silently.
func TestExcluded(t *testing.T) {
	dir := storyPackage(t, "func StoryTagged() {}", map[string]string{
		"app.go":  "package app\n\nfunc StoryAlways() {}\n",
		"unix.go": "//go:build unix\n\npackage app\n\nfunc StoryUnix() {}\n",
	})
	excluded, err := storybook.Excluded(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range excluded {
		names = append(names, s.Name)
	}
	if diff := cmp.Diff([]string{"StoryAlways", "StoryUnix"}, names); diff != "" {
		t.Errorf("excluded (-want +got):\n%s", diff)
	}
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"StoryTagged"}, []string{stories[0].Name}); diff != "" {
		t.Errorf("stories (-want +got):\n%s", diff)
	}
}

// A package with no story funcs is an error, not an empty list —
// preview servers tolerate it explicitly, silent emptiness does not.
func TestDiscoverNoStories(t *testing.T) {
	dir := storyPackage(t, "", nil)
	_, err := storybook.Discover(dir, "story")
	if err == nil || !strings.Contains(err.Error(), "no Story funcs") {
		t.Fatalf("want no-stories error, got %v", err)
	}
}

func TestExportGalleryIndexHidesNonGalleryRows(t *testing.T) {
	dir := storyPackage(t, `import "fmt"

// StoryGallery renders the representative page.
//
//storybook:category pages
//storybook:gallery
//storybook:rendergroup renderPage
func StoryGallery() { fmt.Print("gallery") }

// StoryAll renders an exhaustive-set page.
//
//storybook:category pages
//storybook:rendergroup renderPage
func StoryAll() { fmt.Print("all") }
`, nil)
	stories, err := storybook.Discover(dir, "story")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(t.Context(), out, stories); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	row := func(name string) string {
		i := strings.Index(body, `data-name="`+name+`"`)
		if i < 0 {
			t.Fatalf("%s row missing:\n%s", name, body)
		}
		start := strings.LastIndex(body[:i], "<a class=\"story")
		end := strings.Index(body[i:], "</a>")
		return body[start : i+end]
	}
	if got := row("StoryAll"); !strings.Contains(got, " hidden") {
		t.Errorf("static export must pre-hide a non-gallery row; row:\n%s", got)
	}
	if got := row("StoryGallery"); strings.Contains(got, " hidden") {
		t.Errorf("static export must show a gallery row; row:\n%s", got)
	}
	if !strings.Contains(body, `<span class="category-name">pages</span>`) {
		t.Errorf("static export must render categories; body:\n%s", body)
	}
	if !strings.Contains(body, `href="grid_renderPage.html"`) {
		t.Errorf("static export sidebar must link the exported grid; body:\n%s", body)
	}
}
