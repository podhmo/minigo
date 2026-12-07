package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The example library serves both independent books through one handler:
// classic renders its interpreted templates while experimental reaches
// only the narrow compiled host boundary.
func TestLibrary(t *testing.T) {
	lib := newLibrary("../../app", "../../experimental")
	h := lib.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
		t.Fatalf("GET / status (-want +got):\n%s\nbody:\n%s", diff, rec.Body.String())
	}
	for _, want := range []string{"classic / RenderUser", "experimental / RenderUserCard", "/books/classic/story/StoryUser", "/books/experimental/story/StoryExperimentalUserCard"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("index misses %q; body:\n%s", want, rec.Body.String())
		}
	}

	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/books/classic/story/StoryUser", "Alice"},
		{"/books/experimental/story/StoryExperimentalUserCard", "compiled host boundary"},
		{"/static/experimental.css", ".experimental-card"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if diff := cmp.Diff(http.StatusOK, rec.Code); diff != "" {
			t.Errorf("GET %s status (-want +got):\n%s\nbody:\n%s", tc.target, diff, rec.Body.String())
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("GET %s misses %q; body:\n%s", tc.target, tc.want, rec.Body.String())
		}
	}
}
