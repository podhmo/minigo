package storybook_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/x/storybook"
)

func libraryBooks(t *testing.T) (*storybook.Book, *storybook.Book) {
	t.Helper()
	makeBook := func(body string) *storybook.Book {
		dir := storyPackage(t, `
import "fmt"

func RenderSame() { fmt.Print("`+body+`") }

// StorySame renders the same named story in two independent books.
func StorySame() { RenderSame() }
`, nil)
		return &storybook.Book{Dir: dir, Tag: "story"}
	}
	return makeBook("alpha-body"), makeBook("beta-body")
}

// A library indexes colliding story and group names without merging the
// books: each namespaced render still delegates to its own Book.
func TestLibraryHandler(t *testing.T) {
	alpha, beta := libraryBooks(t)
	lib := &storybook.Library{Entries: []storybook.LibraryEntry{
		{Name: "alpha", Book: alpha},
		{Name: "beta", Book: beta},
	}}
	h := lib.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Fatalf("GET / status (-want +got):\n%s\nbody:\n%s", diff, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"alpha / RenderSame",
		"beta / RenderSame",
		`data-name="alpha/StorySame"`,
		`data-name="beta/StorySame"`,
		`data-src="/books/alpha/story/StorySame"`,
		`data-src="/books/beta/story/StorySame"`,
		`<div class="lanes" aria-label="books">`,
		`<details class="lane" id="lane-alpha" open>`,
		`<details class="lane" id="lane-beta" open>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index misses %s; body:\n%s", want, body)
		}
	}

	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/books/alpha/story/StorySame", "alpha-body"},
		{"/books/beta/story/StorySame", "beta-body"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if diff := cmp.Diff(tc.want, rec.Body.String()); diff != "" {
			t.Errorf("GET %s body (-want +got):\n%s", tc.target, diff)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/books/alpha/grid/RenderSame", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Fatalf("grid status (-want +got):\n%s", diff)
	}
	if !strings.Contains(rec.Body.String(), `src="/books/alpha/story/StorySame"`) || strings.Contains(rec.Body.String(), "/books/beta/") {
		t.Errorf("alpha grid does not stay in its namespace:\n%s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?g=alpha/RenderSame&w=320", nil))
	body = rec.Body.String()
	if !strings.Contains(body, `src="/books/alpha/grid/RenderSame?embed=1&amp;w=320"`) {
		t.Errorf("embedded grid iframe does not hide inner controls or carry width:\n%s", body)
	}
	if !strings.Contains(body, `href="?w=320&s=alpha%2fStorySame&g=alpha%2fRenderSame"`) {
		t.Errorf("width switch does not keep the selected grid without JavaScript:\n%s", body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/books/alpha/grid/RenderSame?embed=1", nil))
	if strings.Contains(rec.Body.String(), `class="viewport"`) {
		t.Errorf("embedded grid still renders duplicate width controls:\n%s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/books/alpha/grid/RenderSame", nil))
	if !strings.Contains(rec.Body.String(), `class="viewport"`) {
		t.Errorf("direct grid lost its width controls:\n%s", rec.Body.String())
	}

	// The library chrome owns no un-namespaced /story route: that shape
	// would be ambiguous when both books contain the same story name.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/story/StorySame", nil))
	if diff := cmp.Diff(http.StatusNotFound, rec.Code); diff != "" {
		t.Errorf("GET /story/StorySame status (-want +got):\n%s", diff)
	}
}

// The shared /static/ tree answers first-match in entry order because
// applications often use that absolute path, while the per-book URL keeps
// each interpretation explicitly reachable.
func TestLibraryStatic(t *testing.T) {
	alpha, beta := libraryBooks(t)
	for _, dir := range []string{alpha.Dir, beta.Dir} {
		if err := os.MkdirAll(filepath.Join(dir, "static"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(alpha.Dir, "static", "app.css"), "alpha{}\n")
	writeFile(t, filepath.Join(beta.Dir, "static", "app.css"), "beta{}\n")
	writeFile(t, filepath.Join(alpha.Dir, "static", "index.html"), "alpha-index\n")
	writeFile(t, filepath.Join(beta.Dir, "static", "beta-only.css"), "beta-only{}\n")
	lib := &storybook.Library{Entries: []storybook.LibraryEntry{
		{Name: "alpha", Book: alpha},
		{Name: "beta", Book: beta},
	}}
	h := lib.Handler()
	for _, tc := range []struct {
		target, want string
	}{
		{"/static/app.css", "alpha{}\n"},
		{"/static/beta-only.css", "beta-only{}\n"},
		{"/static/index.html", "alpha-index\n"},
		{"/books/beta/static/app.css", "beta{}\n"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if diff := cmp.Diff(tc.want, rec.Body.String()); diff != "" {
			t.Errorf("GET %s body (-want +got):\n%s", tc.target, diff)
		}
	}
}

// Non-GET requests on chrome-shaped paths belong to the shared fallback,
// matching Book.Handler's method split.
func TestLibraryFallbackDispatch(t *testing.T) {
	alpha, beta := libraryBooks(t)
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-From", "fallback")
		w.WriteHeader(http.StatusTeapot)
	})
	lib := &storybook.Library{
		Entries:  []storybook.LibraryEntry{{Name: "alpha", Book: alpha}, {Name: "beta", Book: beta}},
		Fallback: fallback,
	}
	rec := httptest.NewRecorder()
	lib.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/books/alpha/story/StorySame", nil))
	if diff := cmp.Diff(http.StatusTeapot, rec.Code); diff != "" {
		t.Errorf("POST story status (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff("fallback", rec.Header().Get("X-From")); diff != "" {
		t.Errorf("POST story fallback header (-want +got):\n%s", diff)
	}
}

func TestLibraryValidate(t *testing.T) {
	alpha, _ := libraryBooks(t)
	for _, entries := range [][]storybook.LibraryEntry{
		{},
		{{Name: "alpha"}},
		{{Name: "bad/name", Book: alpha}},
		{{Name: "alpha", Book: alpha}, {Name: "alpha", Book: alpha}},
	} {
		lib := &storybook.Library{Entries: entries}
		if _, err := lib.Stories(); err == nil {
			t.Errorf("Stories(%+v): want an error", entries)
		}
	}
}

// Library watch is one shared reload loop across every book: the unified
// index carries the script and a beta-only change publishes to the same
// endpoint.
func TestLibraryWatch(t *testing.T) {
	alpha, beta := libraryBooks(t)
	lib := &storybook.Library{Entries: []storybook.LibraryEntry{
		{Name: "alpha", Book: alpha},
		{Name: "beta", Book: beta},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := lib.Watch(ctx, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if lib.ScriptTag() == "" {
		t.Fatal("want a script tag while watching")
	}
	mux := http.NewServeMux()
	lib.MountLiveReload(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	r, closeEvents := openEventStream(t, ts.URL)
	defer closeEvents()
	if got := readEvent(t, r); got != "retry: 1000\n" {
		t.Fatalf("first message %q", got)
	}
	if err := os.WriteFile(filepath.Join(beta.Dir, "story.go"), []byte("//go:build story\n\npackage app\n\nfunc StoryOther() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readEvent(t, r); got != "event: reload\ndata: \n" {
		t.Errorf("event %q", got)
	}
}
