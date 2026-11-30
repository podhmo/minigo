//go:build story

package setup

import "testing"

func TestHostBinding(t *testing.T) {
	if Answer != 42 {
		t.Errorf("Answer = %d, want 42", Answer)
	}
}

func TestSourceReplacement(t *testing.T) {
	if Message != "replacement" {
		t.Errorf("Message = %q, want replacement", Message)
	}
}

func TestPackageMode(t *testing.T) {
	if DepValue != "source" {
		t.Errorf("DepValue = %q, want source", DepValue)
	}
}
