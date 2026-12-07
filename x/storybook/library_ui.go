package storybook

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Handler serves one cross-book index at /. Story and grid routes are
// namespaced per book and delegate rendering to that entry's Book. The
// chrome claims only GET routes; everything else goes to Fallback when
// one is mounted.
func (l *Library) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if err := l.validate(); err != nil {
			if err := indexTmpl.Execute(w, map[string]any{"Dir": "library", "Err": err.Error()}); err != nil {
				slog.ErrorContext(r.Context(), "library index", "err", err)
			}
			return
		}
		stories, storyErr := l.Stories()
		items := make([]indexItem, len(stories))
		for i, s := range stories {
			items[i] = indexItem{Story: s.Story, Key: s.Key(), Book: s.Book}
		}
		links := indexLinks{
			storyURL: func(it indexItem) string { return "/books/" + it.Book + "/story/" + it.Name },
			gridURL: func(key string) string {
				book, group, _ := strings.Cut(key, "/")
				return "/books/" + book + "/grid/" + group
			},
		}
		excludedStories, _ := l.Excluded()
		excluded := make([]Story, len(excludedStories))
		for i, s := range excludedStories {
			s.Pos = s.Book + ":" + s.Pos
			excluded[i] = s.Story
		}
		td := indexTemplateData(r, items, excluded, l.title(), l.ScriptTag(), links)
		if storyErr != nil {
			td["Err"] = storyErr.Error()
		}
		if err := indexTmpl.Execute(w, td); err != nil {
			slog.ErrorContext(r.Context(), "library index", "err", err)
		}
	})
	mux.HandleFunc("GET /books/{book}/grid/{group}", func(w http.ResponseWriter, r *http.Request) {
		e, ok := l.entry(r.PathValue("book"))
		if !ok {
			l.errorPage(w, http.StatusNotFound, errors.New("no such book"))
			return
		}
		name := r.PathValue("group")
		stories, err := e.Book.Stories()
		if err != nil {
			l.errorPage(w, http.StatusInternalServerError, err)
			return
		}
		var entries []entry
		for _, s := range stories {
			if s.Group == name && !s.IsHTTP() {
				key := e.Name + "/" + s.Name
				entries = append(entries, entry{Story: s, Key: key, Book: e.Name, Href: "/books/" + e.Name + "/story/" + s.Name})
			}
		}
		if len(entries) == 0 {
			l.errorPage(w, http.StatusNotFound, errors.New("no stories in this group"))
			return
		}
		if err := gridTmpl.Execute(w, map[string]any{
			"Index": "/",
			// The grid may render inside the index's preview frame; its
			// back/story links must replace the whole page, not nest a
			// second index inside the first.
			"IndexTarget": "_top",
			"Name":        e.Name + " / " + name,
			"Stories":     entries,
			"W":           r.URL.Query().Get("w"),
			"Widths":      []string{"", "320", "360", "768"},
			"ScriptTag":   l.ScriptTag(),
		}); err != nil {
			slog.ErrorContext(r.Context(), "library grid", "err", err)
		}
	})
	mux.HandleFunc("GET /books/{book}/story/{name}", func(w http.ResponseWriter, r *http.Request) {
		e, ok := l.entry(r.PathValue("book"))
		if !ok {
			l.errorPage(w, http.StatusNotFound, errors.New("no such book"))
			return
		}
		res, err := e.Book.Render(r.Context(), r.PathValue("name"))
		if err != nil {
			l.errorPage(w, http.StatusInternalServerError, err)
			return
		}
		writeRenderedPage(w, res, l.AppendLiveReload)
	})
	mux.Handle("GET /books/{book}/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e, ok := l.entry(r.PathValue("book"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		prefix := "/books/" + e.Name + "/static/"
		http.StripPrefix(prefix, http.FileServer(http.Dir(e.Book.StaticDir()))).ServeHTTP(w, r)
	}))
	mux.Handle("GET /static/", l.sharedStaticHandler())
	l.MountLiveReload(mux)
	if l.Fallback != nil {
		mux.Handle("/", l.Fallback)
	}
	return mux
}

// sharedStaticHandler answers the application-wide /static/ path with
// the first matching file in entry order. Namespaced static URLs remain
// available for collision-free explicit references, but absolute links
// inside rendered stories cannot carry a per-book namespace by themselves.
func (l *Library) sharedStaticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/static/")
		if rel == "" {
			http.NotFound(w, r)
			return
		}
		for _, e := range l.Entries {
			if e.Book == nil {
				continue
			}
			root := e.Book.StaticDir()
			if root == "" {
				continue
			}
			candidate := filepath.Join(root, filepath.FromSlash(rel))
			inside, err := filepath.Rel(root, candidate)
			if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
				continue
			}
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			http.ServeFile(w, r, candidate)
			return
		}
		http.NotFound(w, r)
	})
}

func (l *Library) errorPage(w http.ResponseWriter, status int, err error) {
	if tag := l.ScriptTag(); tag != "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, "<pre>%s</pre>%s", template.HTMLEscapeString(err.Error()), tag)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, err)
}
