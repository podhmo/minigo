package ownt

import (
	"reflect"
	"testing"
)

type double struct {
	*testing.T
	failed bool
}

func (d *double) Errorf(string, ...any) { d.failed = true }

// A test double is built on a testing.T that no runner made.
func TestOwnT(t *testing.T) {
	d := &double{T: new(testing.T)}
	d.Helper()
	d.Log("goes nowhere")
	d.Errorf("x")
	if d.Failed() || !d.failed {
		t.Error("Errorf reached the T")
	}
	d.T.Fail()
	if !d.Failed() {
		t.Error("Failed() = false after Fail")
	}
}

func TestSkipInReflectCall(t *testing.T) {
	reflect.ValueOf(func() { t.Skip("from reflect") }).Call(nil)
	t.Error("Skip returned")
}

func TestAllocsPerRun(t *testing.T) {
	n := 0
	if got := testing.AllocsPerRun(4, func() { n++ }); got != 0 || n != 5 {
		t.Errorf("AllocsPerRun = %v after %d calls, want 0 after 5", got, n)
	}
}
