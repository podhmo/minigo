package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/examples/inertia-ziggylike/routes"
)

func loadWebDefinition(t *testing.T) *routes.Router {
	t.Helper()
	ref, err := webDefinitionRef("../..")
	if err != nil {
		t.Fatal(err)
	}
	router, err := loadDefinition(context.Background(), "../..", ref, noopHandlers())
	if err != nil {
		t.Fatalf("loadDefinition() error = %v", err)
	}
	return router
}

func TestLoadDefinitionEntrypoint(t *testing.T) {
	router := loadWebDefinition(t)
	var got []string
	for _, rt := range router.Routes() {
		got = append(got, rt.Name+":"+rt.Method+":"+rt.Pattern)
		if rt.Action == nil {
			t.Errorf("%s action is nil", rt.Name)
		}
	}
	want := []string{
		"home:GET:/",
		"users.index:GET:/users",
		"users.create:GET:/users/create",
		"users.store:POST:/users",
		"users.show:GET:/users/{id}",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("routes mismatch (-want +got):\n%s", diff)
	}
}

func TestGeneratedZiggyConfigIsCurrent(t *testing.T) {
	router := loadWebDefinition(t)
	got, err := ziggyJSON(router)
	if err != nil {
		t.Fatalf("ziggyJSON() error = %v", err)
	}
	want, err := os.ReadFile("../../frontend/src/generated/ziggy-routes.json")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(string(want), string(got)); diff != "" {
		t.Errorf("generated ziggy config is stale (-want +got):\n%s", diff)
	}
}

func TestDuplicateRouteDefinitionReturnsError(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/duplicate")
	if err != nil {
		t.Fatal(err)
	}
	router, err := loadDefinition(context.Background(), dir, filepath.Join(dir, "web"), noopHandlers())
	if err == nil {
		t.Fatalf("loadDefinition() error = nil; routes = %#v", router.Routes())
	}
	if !strings.Contains(err.Error(), "duplicate route") {
		t.Errorf("error = %q", err)
	}
}
