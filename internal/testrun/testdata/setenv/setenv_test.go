package setenv

import (
	"os"
	"testing"
)

const key = "MINIGO_TESTRUN_SETENV"

func TestRestore(t *testing.T) {
	t.Run("set", func(t *testing.T) {
		t.Setenv(key, "1")
		t.Setenv(key, "2")
		if got := os.Getenv(key); got != "2" {
			t.Errorf("got %q, want 2", got)
		}
	})
	if v, ok := os.LookupEnv(key); ok {
		t.Errorf("still set to %q after the subtest", v)
	}

	if err := os.Setenv(key, "before"); err != nil {
		t.Fatal(err)
	}
	defer os.Unsetenv(key)
	t.Run("overwrite", func(t *testing.T) { t.Setenv(key, "3") })
	if got := os.Getenv(key); got != "before" {
		t.Errorf("got %q after the subtest, want before", got)
	}
}

func TestParallelConflict(t *testing.T) {
	const want = "testing: test using t.Setenv, t.Chdir, or cryptotest.SetGlobalRandom can not use t.Parallel"
	expect := func(t *testing.T, f func()) {
		defer func() {
			if got := recover(); got != want {
				t.Errorf("got panic %v, want %q", got, want)
			}
		}()
		f()
	}
	t.Run("setenv then parallel", func(t *testing.T) {
		t.Setenv(key, "1")
		expect(t, t.Parallel)
	})
	t.Run("parent", func(t *testing.T) {
		t.Parallel()
		t.Run("child", func(t *testing.T) {
			expect(t, func() { t.Setenv(key, "1") })
		})
	})
}
