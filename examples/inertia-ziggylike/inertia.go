package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

// Page is the small Inertia v3 page object this example implements.
type Page struct {
	Component      string         `json:"component"`
	Props          map[string]any `json:"props"`
	URL            string         `json:"url"`
	Version        string         `json:"version"`
	EncryptHistory bool           `json:"encryptHistory"`
}

func writePage(w http.ResponseWriter, r *http.Request, page Page, ziggyJSON []byte, version string) {
	if r.Header.Get("X-Inertia") == "true" {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if v := r.Header.Get("X-Inertia-Version"); v != "" && v != version {
				w.Header().Set("X-Inertia-Location", r.URL.RequestURI())
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Vary", "X-Inertia")
		w.Header().Set("X-Inertia", "true")
		_ = json.NewEncoder(w).Encode(page)
		return
	}

	pageJSON, err := json.Marshal(page)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// encoding/json escapes '<', so the page object cannot close the script
	// element early. Do not HTML-entity encode this JSON.
	var body bytes.Buffer
	fmt.Fprintf(&body, `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>inertia-ziggylike</title>
  <link rel="stylesheet" href="/static/app.css">
</head>
<body>
  <div id="app"></div>
  <script type="application/json" data-page="app">%s</script>
  <script type="application/json" id="ziggy-routes-json">%s</script>
  <script type="module" src="/assets/app.js"></script>
</body>
</html>
`, bytes.TrimSpace(pageJSON), bytes.TrimSpace(ziggyJSON))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "X-Inertia")
	_, _ = body.WriteTo(w)
}

func writePlainNotFound(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Inertia") == "true" {
		w.Header().Set("X-Inertia", "true")
	}
	http.Error(w, "not found", http.StatusNotFound)
}
