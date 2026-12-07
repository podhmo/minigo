package storybook

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// Watch starts polling every book directory and static root (plus
// extraDirs) until ctx is done. Any change publishes one library-wide
// reload event, so the unified index and every open story rejoin the
// same reload loop without starting one watcher per port.
func (l *Library) Watch(ctx context.Context, interval time.Duration, extraDirs ...string) error {
	if err := l.validate(); err != nil {
		return err
	}
	var dirs []string
	for _, e := range l.Entries {
		dir, err := filepath.Abs(e.Book.Dir)
		if err != nil {
			return err
		}
		dirs = append(dirs, dir, e.Book.StaticDir())
	}
	dirs = append(dirs, extraDirs...)
	last, err := fingerprint(dirs)
	if err != nil {
		return err
	}
	l.reload = newBroadcaster()
	go l.poll(ctx, interval, last, dirs)
	return nil
}

// ScriptTag is the markup a library page embeds to reload on changes:
// a script element loading LiveReloadScriptPath while Watch is running,
// "" otherwise.
func (l *Library) ScriptTag() template.HTML {
	if l.reload == nil {
		return ""
	}
	return `<script src="` + LiveReloadScriptPath + `" defer></script>`
}

// AppendLiveReload is the Library counterpart of Book.AppendLiveReload.
func (l *Library) AppendLiveReload(header http.Header, body []byte) []byte {
	if l.reload == nil || !strings.Contains(header.Get("Content-Type"), "html") {
		return body
	}
	header.Del("Content-Length")
	policies := header.Values("Content-Security-Policy")
	for i, policy := range policies {
		policies[i] = relaxConnectSrc(policy)
	}
	return append(body, l.ScriptTag()...)
}

// LiveReloadHandler serves the library-wide live-reload endpoints.
func (l *Library) LiveReloadHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+LiveReloadScriptPath, l.handleLiveReloadScript)
	mux.HandleFunc("GET "+LiveReloadEventsPath, l.handleLiveReloadEvents)
	return mux
}

// MountLiveReload registers both library live-reload endpoints on mux.
func (l *Library) MountLiveReload(mux *http.ServeMux) {
	h := l.LiveReloadHandler()
	mux.Handle("GET "+LiveReloadScriptPath, h)
	mux.Handle("GET "+LiveReloadEventsPath, h)
}

func (l *Library) handleLiveReloadScript(w http.ResponseWriter, r *http.Request) {
	if l.reload == nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	w.Write([]byte(liveReloadScript))
}

func (l *Library) handleLiveReloadEvents(w http.ResponseWriter, r *http.Request) {
	if l.reload == nil {
		http.NotFound(w, r)
		return
	}
	ch, cancel := l.reload.subscribe()
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	if _, err := fmt.Fprint(w, "retry: 1000\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if _, err := fmt.Fprint(w, "event: reload\ndata: \n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

func (l *Library) poll(ctx context.Context, interval time.Duration, last string, dirs []string) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		fp, err := fingerprint(dirs)
		if err != nil {
			slog.ErrorContext(ctx, "storybook library: watch fingerprint", "err", err)
			continue
		}
		if fp == last {
			continue
		}
		last = fp
		l.reload.publish()
		slog.InfoContext(ctx, "storybook library: files changed; reloading pages")
	}
}
