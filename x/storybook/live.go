package storybook

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

func scriptTag(reload *broadcaster) template.HTML {
	if reload == nil {
		return ""
	}
	return `<script src="` + LiveReloadScriptPath + `" defer></script>`
}

func appendLiveReload(reload *broadcaster, header http.Header, body []byte) []byte {
	if reload == nil || !strings.Contains(header.Get("Content-Type"), "html") {
		return body
	}
	header.Del("Content-Length")
	policies := header.Values("Content-Security-Policy")
	for i, policy := range policies {
		policies[i] = relaxConnectSrc(policy)
	}
	return append(body, scriptTag(reload)...)
}

func liveReloadHandler(reload func() *broadcaster) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+LiveReloadScriptPath, func(w http.ResponseWriter, r *http.Request) {
		serveLiveReloadScript(reload(), w, r)
	})
	mux.HandleFunc("GET "+LiveReloadEventsPath, func(w http.ResponseWriter, r *http.Request) {
		serveLiveReloadEvents(reload(), w, r)
	})
	return mux
}

func mountLiveReload(mux *http.ServeMux, reload func() *broadcaster) {
	h := liveReloadHandler(reload)
	mux.Handle("GET "+LiveReloadScriptPath, h)
	mux.Handle("GET "+LiveReloadEventsPath, h)
}

func serveLiveReloadScript(reload *broadcaster, w http.ResponseWriter, r *http.Request) {
	if reload == nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	w.Write([]byte(liveReloadScript))
}

func serveLiveReloadEvents(reload *broadcaster, w http.ResponseWriter, r *http.Request) {
	if reload == nil {
		http.NotFound(w, r)
		return
	}
	ch, cancel := reload.subscribe()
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

func pollLiveReload(ctx context.Context, interval time.Duration, last string, dirs []string, reload *broadcaster, logPrefix string, attrs ...any) {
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
			slog.ErrorContext(ctx, logPrefix+" fingerprint", "err", err)
			continue
		}
		if fp == last {
			continue
		}
		last = fp
		reload.publish()
		slog.InfoContext(ctx, logPrefix+": files changed; reloading pages", attrs...)
	}
}

func writeErrorPage(w http.ResponseWriter, status int, err error, tag template.HTML) {
	if tag != "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, "<pre>%s</pre>%s", template.HTMLEscapeString(err.Error()), tag)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, err)
}
