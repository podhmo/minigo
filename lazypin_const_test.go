package minigo

import (
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

const (
	lazyConstsDir   = "./testdata/lazypin/consts"
	lazyKindsPath   = "github.com/podhmo/minigo/testdata/lazypin/kinds"
	lazyKindLenPath = "github.com/podhmo/minigo/testdata/lazypin/kindlen"
)

// TestLazyConstOnly pins that reading a constant of another package leaves
// that package uninitialized. Go would have run its init before main; a
// package that a script imports without using is not initialized either.
func TestLazyConstOnly(t *testing.T) {
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"Read", int64(7)},
		{"Derived", int64(8)},
		{"Convert", int64(2)},
		{"Switch", int64(2)},
		{"Key", int64(5)},
		{"Loop", int64(700)},
		{"Goroutine", int64(7)},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, lazyConstsDir, tc.fn, tc.want)
				requireReach(t, e, lazyKindsPath, reachIndexed)

				// The initializer still runs when a method needs it.
				requireRunIn(t, e, lazyConstsDir, "Method", "a")
				requireReach(t, e, lazyKindsPath, reachReady)
				requireRunIn(t, e, lazyConstsDir, tc.fn, tc.want)
			})
		}
	}
}

// TestLazyConstMethod pins that a method of a constant sees its package
// initialized, however the call is written, and also when host code such as
// fmt makes it.
func TestLazyConstMethod(t *testing.T) {
	cases := []struct{ fn, want string }{
		{"Method", "a"},
		{"MethodOfVariable", "b"},
		{"MethodValue", "a"},
		{"MethodExpr", "b"},
		{"Interface", "a"},
		{"Assertion", "b"},
		{"Sprint", "a"},
		{"SprintNested", "[a b]"},
		{"Fprint", "b"},
		{"Marshal", `{"k":"a"}`},
		{"MethodInGoroutine", "a"},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.fn, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunIn(t, e, lazyConstsDir, tc.fn, tc.want)
				requireReach(t, e, lazyKindsPath, reachReady)
			})
		}
	}
}

// TestLazyConstNeedsVariable pins the fallback: a package whose constants
// depend on a variable is initialized in full.
func TestLazyConstNeedsVariable(t *testing.T) {
	for _, mode := range lazyModes() {
		t.Run(mode.name, func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunIn(t, e, lazyConstsDir, "NeedsVariable", int64(3))
			requireReach(t, e, lazyKindLenPath, reachReady)
		})
	}
}

// TestLazyConstWhileInitializing reads constants of a package on some script
// goroutines while others initialize it.
func TestLazyConstWhileInitializing(t *testing.T) {
	for range 20 {
		e := NewEngine(".")
		requireRunIn(t, e, lazyConstsDir, "Mixed", int64(4*700+4*1))
	}
}
