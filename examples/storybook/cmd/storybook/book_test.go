package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/x/storybook"
)

const appDir = "../../app"

// Print stories run under the direct minigo CLI too; handler-shaped
// (StoryHttp*) stories need this helper's recorder drive.
var (
	printNames = []string{
		"StoryUser", "StoryUserEscaped", "StoryUserList", "StoryUserListEmpty", "StoryUserLongName",
	}
	httpNames = []string{
		"StoryHttpListUsersByTag", "StoryHttpShowUser", "StoryHttpShowUserNotFound",
	}
)

func storyNames() []string {
	return append(append([]string{}, httpNames...), printNames...)
}

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(appDir, "testdata", "golden", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStories(t *testing.T) {
	b := &storybook.Book{Dir: appDir, Tag: "story"}
	stories, err := b.Stories()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	wantGroup := map[string]string{
		"StoryUser":          "RenderUser",
		"StoryUserEscaped":   "RenderUser",
		"StoryUserLongName":  "RenderUser",
		"StoryUserList":      "RenderUserList",
		"StoryUserListEmpty": "RenderUserList",
	}
	wantCategory := map[string]string{
		"StoryUser":                 "users",
		"StoryUserEscaped":          "users",
		"StoryUserLongName":         "users",
		"StoryUserList":             "users",
		"StoryUserListEmpty":        "users",
		"StoryHttpListUsersByTag":   "http",
		"StoryHttpShowUser":         "http",
		"StoryHttpShowUserNotFound": "http",
	}
	wantGallery := map[string]bool{
		"StoryUser":         true,
		"StoryUserList":     true,
		"StoryHttpShowUser": true,
	}
	for _, s := range stories {
		names = append(names, s.Name)
		if s.Doc == "" || !strings.HasPrefix(s.Pos, filepath.Join(appDir, "story_")) {
			t.Errorf("missing doc or position: %+v", s)
		}
		if want := strings.HasPrefix(s.Name, "StoryHttp"); s.IsHTTP() != want {
			t.Errorf("%s: IsHTTP %v, want %v", s.Name, s.IsHTTP(), want)
		}
		// Stories group by the render function they drive; handler
		// stories call methods only and stay ungrouped.
		if diff := cmp.Diff(wantGroup[s.Name], s.Group); diff != "" {
			t.Errorf("%s: group (-want +got):\n%s", s.Name, diff)
		}
		if diff := cmp.Diff(wantCategory[s.Name], s.Category); diff != "" {
			t.Errorf("%s: category (-want +got):\n%s", s.Name, diff)
		}
		if diff := cmp.Diff(wantGallery[s.Name], s.Gallery); diff != "" {
			t.Errorf("%s: gallery (-want +got):\n%s", s.Name, diff)
		}
	}
	if diff := cmp.Diff(storyNames(), names); diff != "" {
		t.Errorf("stories (-want +got):\n%s", diff)
	}
}

// The direct minigo CLI, not the optional Book helper, is the primitive.
// Its stdout and the native test both match the same body-only goldens.
// It calls a story with no arguments, so it covers the print kind only.
func TestDirectCLIStdout(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "minigo")
	build := exec.Command("go", "build", "-o", cli, "./")
	build.Dir = "../../../../cmd/minigo"
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build minigo: %v\n%s", err, out)
	}
	dir, err := filepath.Abs(appDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range printNames {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(cli, "run", "--tags", "story", dir, name)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			got, err := cmd.Output()
			if err != nil {
				t.Fatalf("direct CLI: %v\n%s", err, &stderr)
			}
			if diff := cmp.Diff(string(golden(t, name)), string(got)); diff != "" {
				t.Errorf("CLI stdout (-golden +got):\n%s", diff)
			}
		})
	}
}

func TestRenderGolden(t *testing.T) {
	b := &storybook.Book{Dir: appDir, Tag: "story"}
	// Handler stories replay the status and headers their recorder captured.
	wantStatus := map[string]int{
		"StoryHttpListUsersByTag":   http.StatusOK,
		"StoryHttpShowUser":         http.StatusOK,
		"StoryHttpShowUserNotFound": http.StatusNotFound,
	}
	for _, name := range storyNames() {
		t.Run(name, func(t *testing.T) {
			got, err := b.Render(context.Background(), name)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(string(golden(t, name)), string(got.Body)); diff != "" {
				t.Errorf("helper output (-golden +got):\n%s", diff)
			}
			want := wantStatus[name]
			if want == 0 {
				want = http.StatusOK
			}
			if diff := cmp.Diff(want, got.Status); diff != "" {
				t.Errorf("status (-want +got):\n%s", diff)
			}
		})
	}
	// The list handler reports the match count in a response header;
	// only the HTTP kind surfaces it.
	res, err := b.Render(context.Background(), "StoryHttpListUsersByTag")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"2"}, res.Header["X-Total-Count"]); diff != "" {
		t.Errorf("X-Total-Count (-want +got):\n%s", diff)
	}
}

// Neither an importable package nor a successful native build is needed.
func TestRenderMainPackage(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"handler.go", "story_page.go"} {
		src, err := os.ReadFile(filepath.Join(appDir, name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, name), string(bytes.Replace(src, []byte("package app"), []byte("package main"), 1)))
	}
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/server\n\ngo 1.26.0\n")
	writeFile(t, filepath.Join(dir, "main.go"), "package main\nfunc main() { panic(\"server must not start\") }\nfunc unfinished() { undefinedFunction() }\n")
	got, err := (&storybook.Book{Dir: dir, Tag: "story"}).Render(context.Background(), "StoryUser")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(string(golden(t, "StoryUser")), string(got.Body)); diff != "" {
		t.Errorf("package main (-golden +got):\n%s", diff)
	}
}

func TestRenderRejectsNonStory(t *testing.T) {
	for _, name := range []string{"StoryMissing", "RenderUser"} {
		_, err := (&storybook.Book{Dir: appDir, Tag: "story"}).Render(context.Background(), name)
		if err == nil || !strings.Contains(err.Error(), "not a story") {
			t.Fatalf("want non-story error, got %v", err)
		}
	}
}

func TestExport(t *testing.T) {
	out := t.TempDir()
	b := &storybook.Book{Dir: appDir, Tag: "story"}
	stories, err := b.Stories()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stories {
		if !bytes.Contains(index, []byte(`href="`+s.Name+`.html"`)) {
			t.Errorf("index misses %s", s.Name)
		}
		got, err := os.ReadFile(filepath.Join(out, s.Name+".html"))
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(string(golden(t, s.Name)), string(got)); diff != "" {
			t.Errorf("export (-golden +got):\n%s", diff)
		}
	}
	// The snapshot ships the app's assets too, so serving the export root
	// resolves /static/ the way the live preview does.
	if _, err := os.Stat(filepath.Join(out, "static", "app.css")); err != nil {
		t.Errorf("export misses static assets: %v", err)
	}
	// And one variants grid per render function, framing the exported pages.
	grid, err := os.ReadFile(filepath.Join(out, "grid_RenderUser.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(grid, []byte(`src="StoryUserEscaped.html"`)) {
		t.Error("grid misses a variant")
	}
	// The grid renders inside the story iframe; its back link must
	// leave the frame, not nest a second index inside the first.
	if !bytes.Contains(grid, []byte(`href="index.html?view=gallery" target="_top"`)) {
		t.Error("grid back link stays inside the story iframe")
	}
}

// A minimal app with one story and one static asset.
func staticStories(t *testing.T) (string, []storybook.Story) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/staticx\n\ngo 1.26.0\n")
	writeFile(t, filepath.Join(dir, "app.go"), "package app\n")
	writeFile(t, filepath.Join(dir, "story.go"), "//go:build story\n\npackage app\n\nfunc StoryX() {}\n")
	if err := os.MkdirAll(filepath.Join(dir, "static"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "static", "app.css"), "a{}\n")
	b := &storybook.Book{Dir: dir, Tag: "story"}
	stories, err := b.Stories()
	if err != nil {
		t.Fatal(err)
	}
	return dir, stories
}

// http.FileServer serves a symlinked asset, so the snapshot carries its
// contents too.
func TestExportFollowsStaticSymlinks(t *testing.T) {
	dir, stories := staticStories(t)
	if err := os.Symlink("app.css", filepath.Join(dir, "static", "linked.css")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "static", "linked.css"))
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("a{}\n", string(got)); diff != "" {
		t.Errorf("symlinked asset (-want +got):\n%s", diff)
	}
}

// Re-exporting drops assets deleted since the last run, so the snapshot
// mirrors the source instead of merging into it.
func TestExportDropsStaleStaticAssets(t *testing.T) {
	dir, stories := staticStories(t)
	writeFile(t, filepath.Join(dir, "static", "stale.css"), "stale{}\n")
	b := &storybook.Book{Dir: dir, Tag: "story"}
	out := filepath.Join(t.TempDir(), "out")
	if err := b.Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "static", "stale.css")); err != nil {
		t.Fatal(err)
	}
	if err := b.Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "static", "stale.css")); !os.IsNotExist(err) {
		t.Errorf("deleted asset survives re-export: %v", err)
	}
}

// A directory symlink pointing back into the source must not recurse
// forever; the snapshot takes the loop once and moves on. A second link
// to a sibling directory is an alias, not a cycle: the live server
// serves both paths, so the snapshot copies both.
func TestExportStaticLinkCycle(t *testing.T) {
	dir, stories := staticStories(t)
	if err := os.MkdirAll(filepath.Join(dir, "static", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "static", "sub", "x.css"), "x{}\n")
	if err := os.Symlink(".", filepath.Join(dir, "static", "self")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub", filepath.Join(dir, "static", "dup")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.css", filepath.Join("sub", "x.css"), filepath.Join("dup", "x.css")} {
		if _, err := os.Stat(filepath.Join(out, "static", name)); err != nil {
			t.Errorf("export misses %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "static", "self", "self")); !os.IsNotExist(err) {
		t.Errorf("link cycle recursed: %v", err)
	}
}

// The static root itself may be a symlink; it must export its target's
// contents rather than being mistaken for a cycle.
func TestExportStaticRootSymlink(t *testing.T) {
	dir, stories := staticStories(t)
	real := filepath.Join(dir, "real-static")
	if err := os.Rename(filepath.Join(dir, "static"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, "static")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "static", "app.css")); err != nil {
		t.Errorf("export misses root-link assets: %v", err)
	}
}

// Containment is decided on resolved paths: exporting under the real
// directory a symlinked static root points to is still self-copying.
func TestExportRejectsOutputInsideRealStatic(t *testing.T) {
	dir, stories := staticStories(t)
	real := filepath.Join(dir, "real-static")
	if err := os.Rename(filepath.Join(dir, "static"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, "static")); err != nil {
		t.Fatal(err)
	}
	err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(context.Background(), filepath.Join(real, "snap"), stories)
	if err == nil {
		t.Error("export into the resolved static directory must fail")
	}
}

// A StaticDir reached through a symlink inside the output's static dir
// resolves outside it, so the resolved-path check alone passes — but
// the re-export cleanup deletes the link before the copy runs.
func TestExportRejectsStaticLinkInsideOutput(t *testing.T) {
	dir, stories := staticStories(t)
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(filepath.Join(out, "static"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "static"), filepath.Join(out, "static", "real")); err != nil {
		t.Fatal(err)
	}
	b := &storybook.Book{Dir: dir, Tag: "story", Static: filepath.Join(out, "static", "real")}
	if err := b.Export(context.Background(), out, stories); err == nil {
		t.Error("export must refuse a static source linked inside its output")
	}
	if _, err := os.Lstat(filepath.Join(out, "static", "real")); err != nil {
		t.Error("the source link must survive the refused export")
	}
}

// The source must not live inside the output directory either: the
// re-export cleanup would delete the source itself.
func TestExportRejectsStaticInsideOutput(t *testing.T) {
	dir, stories := staticStories(t)
	out := filepath.Join(dir, "out")
	deep := filepath.Join(out, "static", "deeper")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	b := &storybook.Book{Dir: dir, Tag: "story", Static: deep}
	if err := b.Export(context.Background(), out, stories); err == nil {
		t.Error("export must refuse a static source inside its output")
	}
}

// The output root must not live inside the static directory: copying it
// would recurse into itself.
func TestExportRejectsStaticNesting(t *testing.T) {
	dir, stories := staticStories(t)
	err := (&storybook.Book{Dir: dir, Tag: "story"}).Export(context.Background(), filepath.Join(dir, "static", "nested"), stories)
	if err == nil {
		t.Error("export into the static directory must fail")
	}
}

// Exporting into the package directory itself must refuse, not delete
// the application's real assets — a relative -o used to slip the
// dst == src containment check because src is absolute.
func TestExportRejectsOutputCoveringStaticSource(t *testing.T) {
	dir, stories := staticStories(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wd, dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &storybook.Book{Dir: dir, Tag: "story"}
	if err := b.Export(context.Background(), rel, stories); err == nil {
		t.Error("export covering the static source must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "static", "app.css")); err != nil {
		t.Errorf("export deleted the real assets: %v", err)
	}
}

// A `static` that is a regular file is not a mirror source, but the
// unconditional cleanup must still not delete it when -o covers it.
func TestExportRejectsFileStaticSource(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/filesrc\n\ngo 1.26.0\n")
	writeFile(t, filepath.Join(dir, "app.go"), "package app\n")
	writeFile(t, filepath.Join(dir, "story.go"), "//go:build story\n\npackage app\n\nfunc StoryX() {}\n")
	writeFile(t, filepath.Join(dir, "static"), "not a directory\n")
	b := &storybook.Book{Dir: dir, Tag: "story"}
	stories, err := b.Stories()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Export(context.Background(), dir, stories); err == nil {
		t.Error("export covering a file static source must fail")
	}
	got, err := os.ReadFile(filepath.Join(dir, "static"))
	if err != nil {
		t.Fatalf("export deleted the file: %v", err)
	}
	if diff := cmp.Diff("not a directory\n", string(got)); diff != "" {
		t.Errorf("file contents changed (-want +got):\n%s", diff)
	}
}

// When the source static dir disappears between exports, the stale
// mirror must disappear too.
func TestExportDropsStaticWhenSourceGone(t *testing.T) {
	dir, stories := staticStories(t)
	b := &storybook.Book{Dir: dir, Tag: "story"}
	out := filepath.Join(t.TempDir(), "out")
	if err := b.Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "static", "app.css")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "static")); err != nil {
		t.Fatal(err)
	}
	if err := b.Export(context.Background(), out, stories); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "static")); !os.IsNotExist(err) {
		t.Errorf("stale static mirror survives a vanished source: %v", err)
	}
}

func TestHandler(t *testing.T) {
	b := &storybook.Book{Dir: appDir, Tag: "story"}
	wantStatus := map[string]int{
		"StoryHttpListUsersByTag":   http.StatusOK,
		"StoryHttpShowUser":         http.StatusOK,
		"StoryHttpShowUserNotFound": http.StatusNotFound,
	}
	for _, name := range storyNames() {
		rec := httptest.NewRecorder()
		b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/story/"+name+"?name=Ignored", nil))
		want := wantStatus[name]
		if want == 0 {
			want = http.StatusOK
		}
		if diff := cmp.Diff(want, rec.Code); diff != "" {
			t.Errorf("preview status for %s (-want +got):\n%s", name, diff)
		}
		wantType := "text/html; charset=utf-8"
		if name == "StoryHttpShowUserNotFound" {
			wantType = "text/plain; charset=utf-8"
		}
		if diff := cmp.Diff(wantType, rec.Header().Get("Content-Type")); diff != "" {
			t.Errorf("content type for %s (-want +got):\n%s", name, diff)
		}
		if diff := cmp.Diff(string(golden(t, name)), rec.Body.String()); diff != "" {
			t.Errorf("preview for %s (-golden +got):\n%s", name, diff)
		}
	}
	rec := httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `href="?s=StoryUser&amp;view=gallery"`) {
		t.Error("index misses story link")
	}
	if !strings.Contains(body, `target="_blank"`) {
		t.Error("index misses new-tab link for http stories")
	}
	if !strings.Contains(body, `?w=360`) {
		t.Error("index misses viewport widths")
	}
	if !strings.Contains(body, `href="?g=RenderUser&amp;view=gallery"`) {
		t.Error("index misses the variants grid pill")
	}
	if !strings.Contains(body, `data-src="/grid/RenderUser"`) {
		t.Error("grid pill misses the grid document")
	}
	// Story funcs outside the tag guard surface as a warning instead of
	// disappearing silently.
	if !strings.Contains(body, `skipped:`) || !strings.Contains(body, `>StorySkipped<`) {
		t.Error("index misses the skipped-stories warning")
	}
	// ?g previews the variants grid inside the index frame; match the
	// iframe itself, not just a sidebar pill carrying the same src.
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?g=RenderUser", nil))
	if !strings.Contains(rec.Body.String(), `id="frame" name="story" src="/grid/RenderUser?embed=1&amp;view=gallery"`) {
		t.Error("?g should preview the grid in the index frame")
	}
	// ?q filters the nav server-side so the book still works without JS.
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?q=StoryUser+nomatch", nil))
	if !strings.Contains(rec.Body.String(), "no stories match") {
		t.Error("?q with no matches should say so")
	}
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?q=StoryUserEscaped&view=all", nil))
	body = rec.Body.String()
	if !strings.Contains(body, `data-name="StoryUserEscaped"`) {
		t.Error("?q drops a matching story")
	}
	// A non-matching row stays rendered but hidden, so the live filter
	// can un-hide it when the query changes.
	hiddenRow := regexp.MustCompile(`<a class="story[^>]*data-name="StoryUserLongName"[^>]*>`)
	if tag := hiddenRow.FindString(body); !strings.Contains(tag, "hidden") {
		t.Errorf("?q should render non-matching rows hidden, got %q", tag)
	}
	// The grid lays one render function's data-state variants side by side.
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/grid/RenderUser", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Errorf("grid status (-want +got):\n%s", diff)
	}
	for _, name := range []string{"StoryUser", "StoryUserEscaped", "StoryUserLongName"} {
		if !strings.Contains(rec.Body.String(), `src="/story/`+name+`"`) {
			t.Errorf("grid misses %s", name)
		}
	}
	if strings.Contains(rec.Body.String(), "StoryUserList") {
		t.Error("grid leaks another template's variants")
	}
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/grid/Nope", nil))
	if diff := cmp.Diff(http.StatusNotFound, rec.Code); diff != "" {
		t.Errorf("unknown group status (-want +got):\n%s", diff)
	}
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/story/StoryMissing", nil))
	if diff := cmp.Diff(http.StatusInternalServerError, rec.Code); diff != "" {
		t.Errorf("missing story status (-want +got):\n%s", diff)
	}
	// The app's stylesheet is served at its original path.
	rec = httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Errorf("static status (-want +got):\n%s", diff)
	}
	if !strings.Contains(rec.Body.String(), ".avatar") {
		t.Error("static body misses app.css")
	}
}

// -watch is a preview-server option: without -http it is an error.
func TestWatchRequiresHTTP(t *testing.T) {
	err := run(context.Background(), []string{"-watch", appDir}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "-watch requires -http") {
		t.Fatalf("want -watch requires -http, got %v", err)
	}
}

// Watching stamps the reload script on the preview pages — index, grid,
// and HTML story bodies — and serves its endpoints; non-HTML bodies stay
// byte-identical.
func TestHandlerWatch(t *testing.T) {
	b := &storybook.Book{Dir: appDir, Tag: "story"}
	if err := b.Watch(context.Background(), time.Hour); err != nil {
		t.Fatal(err)
	}
	h := b.Handler()
	const tag = `<script src="/_livereload.js" defer></script>`
	for _, target := range []string{"/", "/grid/RenderUser", "/story/StoryUser"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if !strings.Contains(rec.Body.String(), tag) {
			t.Errorf("%s: missing the reload script", target)
		}
	}
	// A non-HTML story response stays byte-identical.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/story/StoryHttpShowUserNotFound", nil))
	if strings.Contains(rec.Body.String(), "_livereload") {
		t.Error("non-HTML response must not get the script")
	}
	// Error pages keep the script too: a page that loses it never
	// rejoins the reload loop once the source is fixed.
	for _, target := range []string{"/story/StoryMissing", "/grid/Nope"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if !strings.Contains(rec.Body.String(), tag) {
			t.Errorf("%s: error page misses the reload script", target)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "html") {
			t.Errorf("%s: error page Content-Type %q", target, ct)
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_livereload.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "EventSource") {
		t.Error("want the live reload script")
	}
}

// A discovery failure still serves: the index shows the error instead of
// crashing, so stories can be added to an empty package live.
func TestHandlerToleratesNoStories(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/empty\n\ngo 1.26.0\n")
	writeFile(t, filepath.Join(dir, "app.go"), "package app\n")
	rec := httptest.NewRecorder()
	(&storybook.Book{Dir: dir, Tag: "story"}).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Errorf("index status (-want +got):\n%s", diff)
	}
	if !strings.Contains(rec.Body.String(), "no Story funcs") {
		t.Error("index misses the discovery error")
	}
}

func TestHandlerReloadsSource(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/preview\n\ngo 1.26.0\n")
	writeFile(t, filepath.Join(dir, "app.go"), "package app\n")
	handler := (&storybook.Book{Dir: dir, Tag: "story"}).Handler()
	for _, text := range []string{"before", "after"} {
		writeFile(t, filepath.Join(dir, "story.go"), "//go:build story\n\npackage app\nimport \"fmt\"\nfunc StoryPage() { fmt.Print(\"<p>"+text+"</p>\") }\n")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/story/StoryPage", nil))
		if diff := cmp.Diff("<p>"+text+"</p>", rec.Body.String()); diff != "" {
			t.Errorf("reload (-want +got):\n%s", diff)
		}
	}
}

func TestRunPrintsStory(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{appDir, "StoryUser"}, &out); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(string(golden(t, "StoryUser")), out.String()); diff != "" {
		t.Errorf("command stdout (-golden +got):\n%s", diff)
	}
}

func writeFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}
