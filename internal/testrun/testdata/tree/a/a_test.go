package a_test

import (
	"os"
	"testing"
)

func TestCwd(t *testing.T) {
	if _, err := os.Stat("a_test.go"); err != nil {
		t.Error(err)
	}
}
