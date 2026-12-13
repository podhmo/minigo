package storybook_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/x/storybook"
)

// Handler's chrome claims only GET routes: the index, /story/, /grid/
// and /static/. Every other request — unmatched paths and non-GET
// methods on chrome paths alike — goes to the book's Fallback, so an
// app mounted there keeps its full method surface (POST forms, partial
// submits) while the chrome keeps browsing GETs.
func TestHandlerFallbackDispatch(t *testing.T) {
	dir := storyPackage(t, "func StoryA() {}", nil)
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-From", "fallback")
		w.WriteHeader(http.StatusTeapot)
	})
	b := &storybook.Book{Dir: dir, Tag: "story", Fallback: fallback}
	h := b.Handler()

	type result struct {
		Code int
		From string
	}
	for _, tc := range []struct {
		method, target string
		want           result
	}{
		{http.MethodGet, "/", result{http.StatusOK, ""}},
		{http.MethodPost, "/", result{http.StatusTeapot, "fallback"}}, // POST / is the app's, not the index's
		{http.MethodGet, "/app/issues", result{http.StatusTeapot, "fallback"}},
		{http.MethodPost, "/story/StoryA", result{http.StatusTeapot, "fallback"}}, // chrome stories are GET-only
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
		got := result{Code: rec.Code, From: rec.Header().Get("X-From")}
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s %s (-want +got):\n%s", tc.method, tc.target, diff)
		}
	}

	// The index names the discovered story: an empty body check would
	// also pass when discovery fails, since the chrome skeleton renders
	// regardless.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), "StoryA") {
		t.Errorf("GET / does not list StoryA; body:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `<details class="lane"`) {
		t.Errorf("single-book index must stay flat without lane disclosures; body:\n%s", rec.Body.String())
	}

	// Without a fallback the unmatched paths answer 404.
	h = (&storybook.Book{Dir: dir, Tag: "story"}).Handler()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/issues", nil))
	if diff := cmp.Diff(http.StatusNotFound, rec.Code); diff != "" {
		t.Errorf("GET /app/issues without Fallback (-want +got):\n%s", diff)
	}
}

func TestHandlerIndexGalleryAndCategories(t *testing.T) {
	dir := storyPackage(t, `import "net/http"

// StoryOverview renders the representative page.
//
//storybook:category issues
//storybook:gallery
//storybook:rendergroup RenderPage
func StoryOverview() { RenderPage() }

// StoryEdge renders an edge case.
//
//storybook:category issues
//storybook:rendergroup RenderPage
func StoryEdge() { RenderPage() }

// StoryHttpCheck drives the handler.
//
//storybook:category http
//storybook:gallery
func StoryHttpCheck(w http.ResponseWriter, r *http.Request) {}

// StoryLoose has no category.
func StoryLoose() { RenderPage() }

func RenderPage() {}
`, nil)
	b := &storybook.Book{Dir: dir, Tag: "story"}
	h := b.Handler()

	row := func(body, name string) string {
		i := strings.Index(body, `data-name="`+name+`"`)
		if i < 0 {
			t.Fatalf("%s row missing:\n%s", name, body)
		}
		start := strings.LastIndex(body[:i], "<a class=\"story")
		end := strings.Index(body[i:], "</a>")
		if start < 0 || end < 0 {
			t.Fatalf("%s row boundaries missing:\n%s", name, body)
		}
		return body[start : i+end]
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`class="viewmodes"`,
		`data-view="gallery"`,
		`<span class="category-name">issues</span>`,
		`<span class="category-name">http</span>`,
		`data-gallery="1"`,
		`kind gallery`,
		`gallery <span>2</span>`,
		`all <span>4</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("gallery index missing %q; body:\n%s", want, body)
		}
	}
	if got := row(body, "StoryEdge"); !strings.Contains(got, " hidden") {
		t.Errorf("default gallery view must hide a non-gallery row; row:\n%s", got)
	}
	if got := row(body, "StoryOverview"); strings.Contains(got, " hidden") {
		t.Errorf("gallery row must stay visible in the default view; row:\n%s", got)
	}
	if n := strings.Count(body, `data-count>1/2</span>`); n != 2 {
		t.Errorf("gallery view must show visible/total counts on the issues group and category, got %d; body:\n%s", n, body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?view=all", nil))
	body = rec.Body.String()
	if got := row(body, "StoryEdge"); strings.Contains(got, " hidden") {
		t.Errorf("all view must show non-gallery rows; row:\n%s", got)
	}
	if strings.Contains(body, `data-count>1/2</span>`) {
		t.Errorf("all view must restore total counts; body:\n%s", body)
	}
	if !strings.Contains(body, `<span class="category-name">other</span>`) {
		t.Errorf("mixed categories must name the uncategorized bucket; body:\n%s", body)
	}
}

func TestGridLinksPreserveGalleryView(t *testing.T) {
	dir := storyPackage(t, `import "fmt"

// StoryOverview renders the representative page.
//
//storybook:gallery
//storybook:rendergroup RenderPage
func StoryOverview() { fmt.Print("overview") }
`, nil)
	h := (&storybook.Book{Dir: dir, Tag: "story"}).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?g=RenderPage&view=all", nil))
	if body := rec.Body.String(); !strings.Contains(body, `/grid/RenderPage?embed=1&amp;view=all`) {
		t.Errorf("index must embed the grid with its collection view; body:\n%s", body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/grid/RenderPage?view=all", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`href="/?view=all"`,
		`href="/?s=StoryOverview&view=all"`,
		`href="?w=320&view=all"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("grid missing view-preserving link %q; body:\n%s", want, body)
		}
	}
}
