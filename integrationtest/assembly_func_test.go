package integrationtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/podhmo/minigo"
)

// A function that a package implements in assembly cannot run. A call stops
// with its name, also when it returns nothing: the caller would go on with
// data that was never written.
func TestAssemblyFuncTraps(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module asm\n\ngo 1.24\n",
		"lib/lib.go": "package lib\n\nfunc Fill(p []byte)\n",
		"lib/lib.s":  "",
		"main.go": `package asm

import "asm/lib"

func Call() byte { p := make([]byte, 1); lib.Fill(p); return p[0] }

func Defer() { defer lib.Fill(nil) }

func Value() { f := lib.Fill; f(nil) }
`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := minigo.NewEngine(dir)
	for _, fn := range []string{"Call", "Defer", "Value"} {
		_, err := e.Run(context.Background(), "asm", fn)
		if err == nil || !strings.Contains(err.Error(), "no implementation for bodiless decl lib.Fill") {
			t.Errorf("%s: got error %v", fn, err)
		}
	}
}
