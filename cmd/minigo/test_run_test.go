package main

import (
	"path/filepath"
	"testing"
)

func TestTestCacheDir(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct{ env, want string }{
		{"off", ""},
		{"relative", ""},
		{dir, filepath.Join(dir, "test")},
	} {
		t.Setenv("MINIGO_CACHE", tt.env)
		if got := testCacheDir(); got != tt.want {
			t.Errorf("MINIGO_CACHE=%s: got %q, want %q", tt.env, got, tt.want)
		}
	}
}
