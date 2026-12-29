package locator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fakeGo puts a go command running script first on PATH and returns a
// function that reports the arguments of every call so far. In the script,
// $GO111MODULE is "off" only for the retry.
func fakeGo(t *testing.T, script string) func() []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake go command is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	src := "#!/bin/sh\necho \"$@\" >> '" + log + "'\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GO111MODULE", "")
	return func() []string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func TestLookupGoPathsUsesOneCall(t *testing.T) {
	calls := fakeGo(t, `printf '%s\n' '/fake/root' '/fake/mod'`)

	got := lookupGoPaths()
	if got.goRootErr != nil || got.goModCacheErr != nil {
		t.Fatalf("lookupGoPaths() = %+v, want no errors", got)
	}
	if diff := cmp.Diff([]string{"/fake/root", "/fake/mod"}, []string{got.goRoot, got.goModCache}); diff != "" {
		t.Errorf("paths mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"env GOROOT GOMODCACHE"}, calls()); diff != "" {
		t.Errorf("go calls mismatch (-want +got):\n%s", diff)
	}
}

func TestLookupGoPathsKeepsNonUTF8Path(t *testing.T) {
	fakeGo(t, `printf '/fake/root\n/caf\351/mod\n'`)

	if got, want := lookupGoPaths().goModCache, "/caf\xe9/mod"; got != want {
		t.Errorf("module cache = %q, want %q", got, want)
	}
}

// An empty value is filled by the retry; the value the first call did
// answer is kept.
func TestLookupGoPathsRetriesEmptyValue(t *testing.T) {
	calls := fakeGo(t, `if [ "$GO111MODULE" = off ]; then
  printf '%s\n' '/retry/root' '/retry/mod'
else
  printf '%s\n' '/first/root' ''
fi`)

	got := lookupGoPaths()
	if diff := cmp.Diff([]string{"/first/root", "/retry/mod"}, []string{got.goRoot, got.goModCache}); diff != "" {
		t.Errorf("paths mismatch (-want +got):\n%s", diff)
	}
	if n := len(calls()); n != 2 {
		t.Errorf("go ran %d times, want 2", n)
	}
}

func TestLookupGoPathsFallsBackWhenGoFails(t *testing.T) {
	fakeGo(t, "exit 1")
	t.Setenv("GOMODCACHE", "/env/mod")

	got := lookupGoPaths()
	if got.goModCacheErr != nil || got.goModCache != "/env/mod" {
		t.Errorf("module cache = %q, %v; want the GOMODCACHE variable", got.goModCache, got.goModCacheErr)
	}
	// Whether the build-time GOROOT exists depends on the machine.
	if (got.goRoot == "") != (got.goRootErr != nil) {
		t.Errorf("GOROOT = %q, %v; want exactly one of path and error", got.goRoot, got.goRootErr)
	}
}

func TestMemoizedGoPathsDoesNotCacheFailure(t *testing.T) {
	calls := 0
	get := memoizedGoPaths(func() goPaths {
		calls++
		if calls == 1 {
			return goPaths{goRootErr: os.ErrNotExist, goModCache: "/mod"}
		}
		return goPaths{goRoot: "/root", goModCache: "/mod"}
	})

	if p := get(); p.goRootErr == nil {
		t.Fatal("first call: want the lookup error")
	}
	for range 2 {
		if p := get(); p.goRootErr != nil || p.goRoot != "/root" {
			t.Fatalf("after recovery: %+v", p)
		}
	}
	if calls != 2 {
		t.Errorf("lookup ran %d times, want 2", calls)
	}
}
