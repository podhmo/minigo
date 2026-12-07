package storybook

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
)

// Handler serves the index at /, each story at /story/<Name>, and the
// application's static assets under /static/ (default <pkgdir>/static),
// so previews pick up stylesheet edits on a plain browser reload. A fresh
// interpretation on each request reflects source and template edits;
// CSS needs no re-execution at all. Story failures answer 500. Print
// stories answer 200; handler-shaped stories replay the status and
// headers their recorder captured.
func (b *Book) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		stories, err := b.Stories()
		if err != nil {
			// No stories yet (or a malformed one): show the error in the
			// nav rather than failing, so the book is usable while the
			// stories are written — and still name the tag-skipped
			// stories, since that error can be exactly "no Story funcs".
			excluded, _ := b.Excluded()
			if err := indexTmpl.Execute(w, map[string]any{
				"Dir":       b.Dir,
				"Err":       err.Error(),
				"Excluded":  excluded,
				"ScriptTag": b.ScriptTag(),
			}); err != nil {
				slog.ErrorContext(r.Context(), "index", "err", err)
			}
			return
		}
		items := make([]indexItem, len(stories))
		for i, s := range stories {
			items[i] = indexItem{Story: s, Key: s.Name}
		}
		links := indexLinks{
			storyURL: func(it indexItem) string { return "/story/" + it.Name },
			gridURL:  func(key string) string { return "/grid/" + key },
		}
		// Story funcs outside the tag guard are reported rather than
		// dropped silently — best-effort: a scan failure must not take
		// the index down.
		excluded, _ := b.Excluded()
		td := indexTemplateData(r, items, excluded, b.Dir, b.ScriptTag(), links)
		if err := indexTmpl.Execute(w, td); err != nil {
			slog.ErrorContext(r.Context(), "index", "err", err)
		}
	})
	mux.HandleFunc("GET /grid/{group}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("group")
		stories, err := b.Stories()
		if err != nil {
			b.errorPage(w, http.StatusInternalServerError, err)
			return
		}
		var entries []entry
		for _, s := range stories {
			if s.Group == name && !s.IsHTTP() {
				entries = append(entries, entry{Story: s, Key: s.Name, Href: "/story/" + s.Name})
			}
		}
		if len(entries) == 0 {
			b.errorPage(w, http.StatusNotFound, errors.New("no stories in this group"))
			return
		}
		if err := gridTmpl.Execute(w, map[string]any{
			"Index": "/",
			// The grid may render inside the index's preview frame; its
			// back/story links must replace the whole page, not nest a
			// second index inside the first.
			"IndexTarget": "_top",
			"Name":        name,
			"Stories":     entries,
			"W":           r.URL.Query().Get("w"),
			"Widths":      []string{"", "320", "360", "768"},
			"ScriptTag":   b.ScriptTag(),
		}); err != nil {
			slog.ErrorContext(r.Context(), "grid", "err", err)
		}
	})
	mux.HandleFunc("GET /story/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		res, err := b.Render(r.Context(), name)
		if err != nil {
			b.errorPage(w, http.StatusInternalServerError, err)
			return
		}
		writeRenderedPage(w, res, b.AppendLiveReload)
	})
	mux.Handle("GET /static/", b.staticHandler())
	b.MountLiveReload(mux)
	// Whatever the chrome did not claim goes to the book's own
	// application, when it mounts one — a handler story driving the
	// real mux gives the preview a fake-data instance of the app, so
	// in-page fetches (partial submits, fragment swaps) run end to end.
	if b.Fallback != nil {
		mux.Handle("/", b.Fallback)
	}
	return mux
}

// writeRenderedPage replays one rendered story. Handler-shaped stories
// recorded real response headers and a status — replay them so the
// preview exercises what the app's handler emits (security headers,
// CSP, non-200 states). The live-reload hook belongs to the serving
// chrome (Book or Library), not to the story's own render boundary.
func writeRenderedPage(w http.ResponseWriter, res *Page, appendLiveReload func(http.Header, []byte) []byte) {
	h := w.Header()
	for k, vs := range res.Header {
		h[k] = vs
	}
	if len(res.Body) > 0 && h.Get("Content-Type") == "" {
		h.Set("Content-Type", "text/html; charset=utf-8")
	}
	// A story opened in its own tab reloads too — only when the
	// response is HTML, so non-HTML bodies stay byte-identical.
	body := appendLiveReload(h, res.Body)
	w.WriteHeader(res.Status)
	w.Write(body)
}

// StaticDir is the absolute path of the directory served under
// /static/: Static when given, <Dir>/static otherwise.
func (b *Book) StaticDir() string {
	dir := b.Static
	if dir == "" {
		dir = filepath.Join(b.Dir, "static")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	return root
}

// staticHandler serves the application's real assets under /static/, the
// same path layout.html-style references use, so previews pick up
// stylesheet edits on a plain browser reload.
func (b *Book) staticHandler() http.Handler {
	root := b.StaticDir()
	if root == "" {
		return http.NotFoundHandler()
	}
	return http.StripPrefix("/static/", http.FileServer(http.Dir(root)))
}

// errorPage answers an error response. While watching it is a small
// HTML page carrying the reload script — a text/plain error cannot run
// it, and a page that loses the script never rejoins the reload loop,
// so a transient mid-edit failure would stick until a manual refresh.
func (b *Book) errorPage(w http.ResponseWriter, status int, err error) {
	if tag := b.ScriptTag(); tag != "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, "<pre>%s</pre>%s", template.HTMLEscapeString(err.Error()), tag)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, err)
}

// resolvePath resolves symlinks in the existing prefix of p and rejoins
// the not-yet-existing tail, so containment checks work on planned paths.
func resolvePath(p string) string {
	rest := ""
	for {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			if rest == "" {
				return real
			}
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
