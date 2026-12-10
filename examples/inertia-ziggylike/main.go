// Command inertia-ziggylike serves a small Inertia v3 + React application whose
// named routes are declared in Go and exported by a minigo-based generator.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/podhmo/minigo/examples/inertia-ziggylike/routes"
	"github.com/podhmo/minigo/examples/inertia-ziggylike/web"
)

type user struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type userStore struct {
	mu     sync.RWMutex
	nextID int
	users  []user
}

func newUserStore() *userStore {
	return &userStore{
		nextID: 3,
		users: []user{
			{ID: 1, Name: "Alice", Email: "alice@example.com"},
			{ID: 2, Name: "Bob", Email: "bob@example.com"},
		},
	}
}

func (s *userStore) list() []user {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]user, len(s.users))
	copy(out, s.users)
	return out
}

func (s *userStore) find(id int) (user, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if u.ID == id {
			return u, true
		}
	}
	return user{}, false
}

func (s *userStore) create(name string) user {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := user{
		ID:    s.nextID,
		Name:  name,
		Email: fmt.Sprintf("user%d@example.com", s.nextID),
	}
	s.nextID++
	s.users = append(s.users, u)
	return u
}

type application struct {
	router  *routes.Router
	store   *userStore
	version func() string
}

func newApplication(version func() string) *application {
	a := &application{store: newUserStore(), version: version}
	router := routes.NewRouter()
	web.Define(router, a.handlers())
	a.router = router
	router.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("public/assets"))))
	router.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	return a
}

func (a *application) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

func (a *application) render(w http.ResponseWriter, r *http.Request, component string, props map[string]any) {
	if props == nil {
		props = map[string]any{}
	}
	if _, ok := props["errors"]; !ok {
		props["errors"] = map[string]any{}
	}
	version := a.version()
	page := Page{
		Component:      component,
		Props:          props,
		URL:            r.URL.RequestURI(),
		Version:        version,
		EncryptHistory: false,
	}
	writePage(w, r, page, version)
}

func (a *application) handlers() routes.Handlers {
	return routes.Handlers{
		Home:        routes.Handler(a.home),
		UsersIndex:  routes.Handler(a.usersIndex),
		UsersCreate: routes.Handler(a.usersCreate),
		UsersStore:  routes.Handler(a.createUser),
		UsersShow:   routes.Handler(a.usersShow),
	}
}

func (a *application) home(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "Home", map[string]any{
		"userCount": len(a.store.list()),
	})
}

func (a *application) usersIndex(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "Users/Index", map[string]any{
		"users": a.store.list(),
	})
}

func (a *application) usersCreate(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "Users/Create", map[string]any{})
}

func (a *application) usersShow(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writePlainNotFound(w, r)
		return
	}
	u, ok := a.store.find(id)
	if !ok {
		writePlainNotFound(w, r)
		return
	}
	a.render(w, r, "Users/Show", map[string]any{
		"user": u,
	})
}

func readUserName(r *http.Request) (string, error) {
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return "", err
		}
		return strings.TrimSpace(body.Name), nil
	}
	if err := r.ParseForm(); err != nil {
		return "", err
	}
	return strings.TrimSpace(r.Form.Get("name")), nil
}

func (a *application) createUser(w http.ResponseWriter, r *http.Request) {
	name, err := readUserName(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if name == "" {
		a.render(w, r, "Users/Create", map[string]any{
			"errors": map[string]any{"name": "name is required"},
		})
		return
	}
	u := a.store.create(name)
	rt, _ := a.router.Lookup("users.show")
	location := rt.URL(map[string]string{"id": strconv.Itoa(u.ID)})
	if r.Header.Get("X-Inertia") == "true" {
		w.Header().Set("X-Inertia", "true")
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func assetVersion() string {
	b, err := os.ReadFile("public/assets/app.js")
	if err != nil {
		return "dev"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

func runMain(ctx context.Context, argv []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("inertia-ziggylike", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	handler := newApplication(assetVersion)
	slog.InfoContext(ctx, "listening", "addr", *addr)
	if err := http.ListenAndServe(*addr, handler); err != nil {
		slog.ErrorContext(ctx, "server failed", "error", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(runMain(context.Background(), os.Args[1:], os.Stderr))
}
