package locator

import (
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// getGoRoot finds the GOROOT of the local toolchain by calling `go env
// GOROOT`. When the go command cannot answer — most importantly when the
// current module triggers a toolchain download that is unavailable — it
// falls back to the runtime's build-time GOROOT, but only when that tree
// still exists here. The fallback keeps directory-only programs usable on
// machines without a go command; standard-library resolution just stays
// unavailable when no usable tree exists.
func getGoRoot() (string, error) {
	value, err := goEnv("GOROOT")
	if err == nil {
		return value, nil
	}
	if root := build.Default.GOROOT; root != "" {
		if st, statErr := os.Stat(filepath.Join(root, "src")); statErr == nil && st.IsDir() {
			return root, nil
		}
	}
	return "", err
}

// getGoModCache finds the module cache by calling `go env GOMODCACHE`,
// falling back to the same environment/default chain the go command uses:
// GOMODCACHE, then the first GOPATH entry's pkg/mod, then ~/go/pkg/mod.
// The fallback need not exist; resolution stats it only when a require
// claims an import.
func getGoModCache() (string, error) {
	value, err := goEnv("GOMODCACHE")
	if err == nil {
		return value, nil
	}
	if cache := os.Getenv("GOMODCACHE"); cache != "" {
		return cache, nil
	}
	for _, dir := range filepath.SplitList(os.Getenv("GOPATH")) {
		if dir != "" {
			return filepath.Join(dir, "pkg", "mod"), nil
		}
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil && home != "" {
		return filepath.Join(home, "go", "pkg", "mod"), nil
	}
	return "", err
}

// goEnv runs `go env <key>` and returns the trimmed value. A failed lookup
// is retried outside module mode with the local toolchain: toolchain
// selection can otherwise make even these static values unavailable when a
// module's go directive names a toolchain that cannot be downloaded.
func goEnv(key string) (string, error) {
	value, err := runGoEnv(key, nil)
	if err == nil {
		return value, nil
	}

	env := append(os.Environ(), "GO111MODULE=off", "GOTOOLCHAIN=local")
	value, retryErr := runGoEnv(key, env)
	if retryErr == nil {
		return value, nil
	}
	return "", fmt.Errorf("failed to run 'go env %s': %w (module-independent retry: %v)", key, err, retryErr)
}

func runGoEnv(key string, env []string) (string, error) {
	cmd := exec.Command("go", "env", key)
	if env != nil {
		cmd.Env = env
	}
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(output))
	if value == "" {
		return "", fmt.Errorf("empty output")
	}
	return value, nil
}

// getGoRootOnce / getGoModCacheOnce memoize the `go env` lookups per
// process: they spawn a subprocess each and the values cannot change
// during a run. Failures are not cached, so a transient subprocess
// error does not poison every later lookup.
var (
	getGoRootOnce     = memoized(getGoRoot)
	getGoModCacheOnce = memoized(getGoModCache)
)

// memoized caches fn's first successful result; a failed call is
// retried on the next call instead of sticking like sync.OnceValues.
func memoized(fn func() (string, error)) func() (string, error) {
	var mu sync.Mutex
	var value string
	var ok bool
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if ok {
			return value, nil
		}
		v, err := fn()
		if err != nil {
			return "", err
		}
		value, ok = v, true
		return v, nil
	}
}
