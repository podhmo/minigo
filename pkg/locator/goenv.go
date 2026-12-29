package locator

import (
	"errors"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// goPaths holds the two toolchain locations resolution needs. Each has its
// own error: a missing GOROOT must not hide a usable module cache.
type goPaths struct {
	goRoot        string
	goRootErr     error
	goModCache    string
	goModCacheErr error
}

// lookupGoPaths asks the go command for both locations at once, since
// starting it is most of the startup time of a small script. A value the go
// command cannot provide comes from fallbackGoRoot or fallbackGoModCache.
func lookupGoPaths() goPaths {
	env, err := goEnv()
	p := goPaths{goRoot: env.GOROOT, goModCache: env.GOMODCACHE}
	if p.goRoot == "" {
		if p.goRoot = fallbackGoRoot(); p.goRoot == "" {
			p.goRootErr = err
		}
	}
	if p.goModCache == "" {
		if p.goModCache = fallbackGoModCache(); p.goModCache == "" {
			p.goModCacheErr = err
		}
	}
	return p
}

// fallbackGoRoot returns the runtime's build-time GOROOT for when the go
// command cannot answer — most importantly when the current module triggers
// a toolchain download that is unavailable — but only when that tree still
// exists here. The fallback keeps directory-only programs usable on
// machines without a go command; standard-library resolution just stays
// unavailable when no usable tree exists.
func fallbackGoRoot() string {
	if root := build.Default.GOROOT; root != "" {
		if st, err := os.Stat(filepath.Join(root, "src")); err == nil && st.IsDir() {
			return root
		}
	}
	return ""
}

// fallbackGoModCache follows the same environment/default chain the go
// command uses: GOMODCACHE, then the first GOPATH entry's pkg/mod, then
// ~/go/pkg/mod. The result need not exist; resolution stats it only when a
// require claims an import.
func fallbackGoModCache() string {
	if cache := os.Getenv("GOMODCACHE"); cache != "" {
		return cache
	}
	for _, dir := range filepath.SplitList(os.Getenv("GOPATH")) {
		if dir != "" {
			return filepath.Join(dir, "pkg", "mod")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "go", "pkg", "mod")
	}
	return ""
}

// goEnvValues holds the variables goEnv requests.
type goEnvValues struct {
	GOROOT     string
	GOMODCACHE string
}

func (v goEnvValues) complete() bool { return v.GOROOT != "" && v.GOMODCACHE != "" }

// goEnv runs `go env` once for all of goEnvValues. A lookup that fails or
// leaves a value empty is retried outside module mode with the local
// toolchain: toolchain selection can otherwise make even these static
// values unavailable when a module's go directive names a toolchain that
// cannot be downloaded. The error is non-nil when a value is still empty;
// the other one is valid even then.
func goEnv() (goEnvValues, error) {
	values, err := runGoEnv(nil)
	if values.complete() {
		return values, nil
	}

	env := append(os.Environ(), "GO111MODULE=off", "GOTOOLCHAIN=local")
	retry, retryErr := runGoEnv(env)
	if values.GOROOT == "" {
		values.GOROOT = retry.GOROOT
	}
	if values.GOMODCACHE == "" {
		values.GOMODCACHE = retry.GOMODCACHE
	}
	if values.complete() {
		return values, nil
	}
	return values, fmt.Errorf("failed to run 'go env GOROOT GOMODCACHE': %w (module-independent retry: %v)", err, retryErr)
}

// runGoEnv makes one `go env` call. An incomplete answer is an error, but
// the values it did contain are still returned. It reads the plain output,
// one value per line, because -json replaces the bytes of a path that is not
// valid UTF-8.
func runGoEnv(env []string) (goEnvValues, error) {
	var values goEnvValues
	cmd := exec.Command("go", "env", "GOROOT", "GOMODCACHE")
	if env != nil {
		cmd.Env = env
	}
	output, err := cmd.Output()
	if err != nil {
		return values, err
	}
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(lines) != 2 {
		return values, fmt.Errorf("got %d lines, want 2", len(lines))
	}
	values.GOROOT, values.GOMODCACHE = strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
	if !values.complete() {
		return values, errors.New("empty value")
	}
	return values, nil
}

// goPathsOnce memoizes lookupGoPaths per process: it spawns a subprocess
// and the values cannot change during a run.
var goPathsOnce = memoizedGoPaths(lookupGoPaths)

// memoizedGoPaths caches fn's first result without errors. A failed lookup
// is retried on the next call instead of sticking like sync.OnceValue, so a
// transient subprocess error does not poison every later lookup.
func memoizedGoPaths(fn func() goPaths) func() goPaths {
	var mu sync.Mutex
	var cached goPaths
	var ok bool
	return func() goPaths {
		mu.Lock()
		defer mu.Unlock()
		if ok {
			return cached
		}
		p := fn()
		if p.goRootErr == nil && p.goModCacheErr == nil {
			cached, ok = p, true
		}
		return p
	}
}
