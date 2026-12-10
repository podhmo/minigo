package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/examples/inertia-ziggylike/routes"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	registry, err := loadRegistry(context.Background(), ".")
	if err != nil {
		t.Fatalf("loadRegistry() error = %v", err)
	}
	return newApplication(registry, newUserStore(), func() string { return "test-version" })
}

func TestLoadRegistry(t *testing.T) {
	registry, err := loadRegistry(context.Background(), ".")
	if err != nil {
		t.Fatalf("loadRegistry() error = %v", err)
	}
	var got []string
	for _, rt := range registry.Routes() {
		got = append(got, rt.Name+":"+rt.Method+":"+rt.Pattern+":"+rt.Component)
	}
	want := []string{
		"home:GET:/:Home",
		"users.index:GET:/users:Users/Index",
		"users.create:GET:/users/create:Users/Create",
		"users.store:POST:/users:",
		"users.show:GET:/users/{id}:Users/Show",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("routes mismatch (-want +got):\n%s", diff)
	}
}

func TestInitialHTML(t *testing.T) {
	h := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/users/1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<div id="app"></div>`,
		`<script type="application/json" data-page="app">`,
		`"component":"Users/Show"`,
		`"name":"Alice"`,
		`<script type="application/json" id="ziggy-routes-json">`,
		`"users.show"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q", want)
		}
	}
}

func TestDuplicateRouteDefinitionReturnsError(t *testing.T) {
	registry, err := loadRegistryRef(context.Background(), "./testdata/duplicate", "./testdata/duplicate/web")
	if err == nil {
		t.Fatalf("loadRegistry() error = nil; routes = %#v", registry.Routes())
	}
	if !strings.Contains(err.Error(), "duplicate route") {
		t.Errorf("error = %q", err)
	}
}

func TestInertiaJSON(t *testing.T) {
	h := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/users", nil)
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Inertia-Version", "test-version")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Inertia"); got != "true" {
		t.Errorf("X-Inertia = %q", got)
	}
	if got := rec.Header().Get("Vary"); got != "X-Inertia" {
		t.Errorf("Vary = %q", got)
	}
	var page Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("page JSON: %v", err)
	}
	if page.Component != "Users/Index" {
		t.Errorf("component = %q", page.Component)
	}
	if page.URL != "/users" {
		t.Errorf("url = %q", page.URL)
	}
	if page.Version != "test-version" {
		t.Errorf("version = %q", page.Version)
	}
}

func TestInertiaVersionMismatch(t *testing.T) {
	h := testHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/users", nil)
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Inertia-Version", "old-version")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Inertia-Location"); got != "/users" {
		t.Errorf("X-Inertia-Location = %q", got)
	}
}

func TestZiggyConfig(t *testing.T) {
	registry := routes.NewRegistry()
	registry.Get("home", "/", "Home")
	registry.Get("users.show", "/users/{id}", "Users/Show")
	got := registry.ZiggyConfig("http://example.com")

	if got.Defaults == nil {
		t.Fatal("defaults is nil")
	}
	home := got.Routes["home"]
	if home.URI != "/" {
		t.Errorf("home uri = %q", home.URI)
	}
	show := got.Routes["users.show"]
	if show.URI != "users/{id}" {
		t.Errorf("show uri = %q", show.URI)
	}
	if diff := cmp.Diff([]string{"GET", "HEAD"}, show.Methods); diff != "" {
		t.Errorf("methods mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"id"}, show.Parameters); diff != "" {
		t.Errorf("parameters mismatch (-want +got):\n%s", diff)
	}
}

func TestCreateUserRedirect(t *testing.T) {
	h := testHandler(t)
	form := url.Values{"name": {"Charlie"}}
	req := httptest.NewRequest(http.MethodPost, "http://example.com/users", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Inertia", "true")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/users/3" {
		t.Errorf("Location = %q", got)
	}
}

func TestCreateUserValidationError(t *testing.T) {
	h := testHandler(t)
	req := httptest.NewRequest(http.MethodPost, "http://example.com/users", strings.NewReader(`{"name":""}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Inertia", "true")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"name":"name is required"`) {
		t.Errorf("body does not contain validation error: %s", rec.Body.String())
	}
}
