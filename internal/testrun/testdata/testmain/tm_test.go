package testmain

import (
	"fmt"
	"os"
	"testing"
)

var ready bool

func TestMain(m *testing.M) {
	fmt.Println("setup")
	ready = true
	code := m.Run()
	fmt.Println("teardown", code)
	os.Exit(code)
}

func TestReady(t *testing.T) {
	if !ready || V() != 1 {
		t.Fatal("TestMain did not run first")
	}
}

func TestSkipped(t *testing.T) {
	t.Skip("not here")
}
