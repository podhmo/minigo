// Package routes defines the small route-registration vocabulary used by
// web/routes.go. Router records calls for the client-side route table while
// registering the same handlers on a real http.ServeMux.
package routes

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// Handler is the action signature passed through the route script. It is a
// distinct type so web/routes.go can mention it without importing net/http.
type Handler func(http.ResponseWriter, *http.Request)

// Handlers is the host implementation surface wired by web/routes.go.
type Handlers struct {
	Home        Handler
	UsersIndex  Handler
	UsersCreate Handler
	UsersStore  Handler
	UsersShow   Handler
}

// Route is one named route shared by the Go mux and the client-side
// ziggylike helper.
type Route struct {
	Name    string
	Method  string
	Pattern string
	Action  Handler
}

// Methods returns the methods advertised to Ziggy. HEAD is implicit for GET.
func (r Route) Methods() []string {
	if r.Method == "GET" {
		return []string{"GET", "HEAD"}
	}
	return []string{r.Method}
}

// ParamNames returns simple ServeMux wildcard names in pattern order.
func (r Route) ParamNames() []string {
	var names []string
	for _, part := range strings.Split(r.Pattern, "/") {
		if len(part) > 2 && strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			names = append(names, strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}"))
		}
	}
	return names
}

// URL expands simple `{name}` path parameters. Values are not escaped here;
// this example only uses integer ids.
func (r Route) URL(params map[string]string) string {
	u := r.Pattern
	for name, value := range params {
		u = strings.ReplaceAll(u, "{"+name+"}", value)
	}
	return u
}

// ZiggyRoute is the subset of ziggy-js configuration this example uses.
type ZiggyRoute struct {
	URI        string   `json:"uri"`
	Methods    []string `json:"methods"`
	Domain     any      `json:"domain"`
	Parameters []string `json:"parameters,omitempty"`
}

// ZiggyConfig is embedded into the initial HTML and passed to ziggy-js.
type ZiggyConfig struct {
	URL      string                `json:"url"`
	Port     any                   `json:"port"`
	Defaults map[string]string     `json:"defaults"`
	Routes   map[string]ZiggyRoute `json:"routes"`
}

// Registry collects route declarations in declaration order.
type Registry struct {
	mu     sync.RWMutex
	order  []string
	byName map[string]Route
}

func NewRegistry() *Registry {
	return &Registry{byName: map[string]Route{}}
}

func (g *Registry) Register(method, name, pattern string, action Handler) {
	method = strings.ToUpper(method)
	if name == "" || pattern == "" {
		panic("routes.Register: name and pattern are required")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.byName[name]; exists {
		panic(fmt.Sprintf("routes.Register: duplicate route %q", name))
	}
	g.byName[name] = Route{Name: name, Method: method, Pattern: pattern, Action: action}
	g.order = append(g.order, name)
}

func (g *Registry) Get(name, pattern string, action Handler) {
	g.Register("GET", name, pattern, action)
}

func (g *Registry) Post(name, pattern string, action Handler) {
	g.Register("POST", name, pattern, action)
}

func (g *Registry) Routes() []Route {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]Route, 0, len(g.order))
	for _, name := range g.order {
		out = append(out, g.byName[name])
	}
	return out
}

func (g *Registry) Lookup(name string) (Route, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	r, ok := g.byName[name]
	return r, ok
}

// ZiggyConfig converts the registry to the configuration shape consumed by
// ziggy-js. Ziggy URIs are relative except for the root route.
func (g *Registry) ZiggyConfig(baseURL string) ZiggyConfig {
	z := ZiggyConfig{
		URL:      strings.TrimRight(baseURL, "/"),
		Port:     nil,
		Defaults: map[string]string{},
		Routes:   map[string]ZiggyRoute{},
	}
	for _, r := range g.Routes() {
		uri := strings.TrimPrefix(r.Pattern, "/")
		if r.Pattern == "/" {
			uri = "/"
		}
		z.Routes[r.Name] = ZiggyRoute{
			URI:        uri,
			Methods:    r.Methods(),
			Domain:     nil,
			Parameters: r.ParamNames(),
		}
	}
	return z
}

// Router is the real HTTP router passed through the interpreted route script.
// It keeps a Registry so the same declarations can be exported as ziggy-js
// configuration.
type Router struct {
	mux      *http.ServeMux
	registry *Registry
}

func NewRouter() *Router {
	return &Router{mux: http.NewServeMux(), registry: NewRegistry()}
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mux.ServeHTTP(w, req)
}

func (r *Router) Handle(pattern string, handler http.Handler) {
	r.mux.Handle(pattern, handler)
}

func (r *Router) Routes() []Route {
	return r.registry.Routes()
}

func (r *Router) Lookup(name string) (Route, bool) {
	return r.registry.Lookup(name)
}

func (r *Router) ZiggyConfig(baseURL string) ZiggyConfig {
	return r.registry.ZiggyConfig(baseURL)
}

func muxPattern(pattern string) string {
	if pattern == "/" {
		return "/{$}"
	}
	return pattern
}

func (r *Router) Get(name, pattern string, action Handler) {
	r.register("GET", name, pattern, action)
}

func (r *Router) Post(name, pattern string, action Handler) {
	r.register("POST", name, pattern, action)
}

func (r *Router) register(method, name, pattern string, action Handler) {
	if action == nil {
		panic(fmt.Sprintf("routes.Router: %s %q action is nil", method, name))
	}
	r.registry.Register(method, name, pattern, action)
	r.mux.HandleFunc(method+" "+muxPattern(pattern), action)
}
