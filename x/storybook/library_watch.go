package storybook

import (
	"context"
	"html/template"
	"net/http"
	"path/filepath"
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
	go pollLiveReload(ctx, interval, last, dirs, l.reload, "storybook library:")
	return nil
}

// ScriptTag is the markup a library page embeds to reload on changes.
func (l *Library) ScriptTag() template.HTML {
	return scriptTag(l.reload)
}

// AppendLiveReload is the Library counterpart of Book.AppendLiveReload.
func (l *Library) AppendLiveReload(header http.Header, body []byte) []byte {
	return appendLiveReload(l.reload, header, body)
}

// LiveReloadHandler serves the library-wide live-reload endpoints.
func (l *Library) LiveReloadHandler() http.Handler {
	return liveReloadHandler(func() *broadcaster { return l.reload })
}

// MountLiveReload registers both library live-reload endpoints on mux.
func (l *Library) MountLiveReload(mux *http.ServeMux) {
	mountLiveReload(mux, func() *broadcaster { return l.reload })
}
