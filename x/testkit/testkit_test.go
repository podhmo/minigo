package testkit_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/x/testkit"
)

const depImportPath = "github.com/podhmo/minigo/x/testkit/testdata/setup/dep"

func runSetupFixture(t *testing.T, isolate bool, count int) (string, int, error) {
	t.Helper()
	ctx := context.Background()
	dir, err := filepath.Abs("testdata/setup")
	if err != nil {
		t.Fatal(err)
	}
	setupCalls := 0
	var out bytes.Buffer
	err = testkit.Run(ctx, testkit.Options{
		Dir:     dir,
		Out:     &out,
		Verbose: true,
		Tagged:  "story",
		Isolate: isolate,
		Count:   count,
		Modes:   map[string]minigo.PackageMode{depImportPath: minigo.ModeSource},
		Setup: func(e *minigo.Engine) error {
			setupCalls++
			testingPkg, err := e.Package(ctx, "testing")
			if err != nil {
				return fmt.Errorf("testing binding is not installed: %w", err)
			}
			if _, ok := testingPkg.Globals.Get("T"); !ok {
				return errors.New("testing binding is missing T")
			}
			flagPkg, err := e.Package(ctx, "flag")
			if err != nil {
				return fmt.Errorf("flag binding is not installed: %w", err)
			}
			if _, ok := flagPkg.Globals.Get("NewFlagSet"); !ok {
				return errors.New("flag binding is missing NewFlagSet")
			}
			e.Bind("example.com/driver", nil)
			e.Bind("example.com/hostonly", map[string]any{
				"Answer": func() int { return 42 },
			})
			e.Bind(depImportPath, map[string]any{
				"Value": func() string { return "host" },
			})
			return e.ReplaceSourceFunc(ctx, dir, "message", func() string { return "replacement" })
		},
	})
	return out.String(), setupCalls, err
}

func TestRunSetupConfiguresTaggedTests(t *testing.T) {
	got, setupCalls, err := runSetupFixture(t, false, 1)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if diff := cmp.Diff(1, setupCalls); diff != "" {
		t.Errorf("Setup call count mismatch (-want +got):\n%s", diff)
	}
	for _, want := range []string{
		"--- PASS: TestHostBinding",
		"--- PASS: TestSourceReplacement",
		"--- PASS: TestPackageMode",
		"ok  \tgithub.com/podhmo/minigo/x/testkit/testdata/setup",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestRunSetupIsInheritedByIsolatedSessions(t *testing.T) {
	got, setupCalls, err := runSetupFixture(t, true, 2)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if diff := cmp.Diff(1, setupCalls); diff != "" {
		t.Errorf("Setup call count mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(2, strings.Count(got, "--- PASS: TestHostBinding")); diff != "" {
		t.Errorf("isolated TestHostBinding count mismatch (-want +got):\n%s\noutput:\n%s", diff, got)
	}
	if diff := cmp.Diff(2, strings.Count(got, "--- PASS: TestSourceReplacement")); diff != "" {
		t.Errorf("isolated TestSourceReplacement count mismatch (-want +got):\n%s\noutput:\n%s", diff, got)
	}
	if diff := cmp.Diff(2, strings.Count(got, "--- PASS: TestPackageMode")); diff != "" {
		t.Errorf("isolated TestPackageMode count mismatch (-want +got):\n%s\noutput:\n%s", diff, got)
	}
}

func TestRunSetupError(t *testing.T) {
	sentinel := errors.New("setup boom")
	err := testkit.Run(context.Background(), testkit.Options{
		Dir:    "testdata/setup",
		Tagged: "story",
		Setup: func(e *minigo.Engine) error {
			return sentinel
		},
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("Run error = %v, want sentinel", err)
	}
	if errors.Is(err, testkit.ErrFailed) {
		t.Fatalf("Run error = %v, did not want ErrFailed", err)
	}
	if diff := cmp.Diff("minigo test: setup failed: setup boom", err.Error()); diff != "" {
		t.Errorf("error mismatch (-want +got):\n%s", diff)
	}
}
