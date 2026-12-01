package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func main() {
	selftest := len(os.Args) == 2 && os.Args[1] == "-selftest"
	if !selftest {
		fmt.Fprintln(os.Stderr, "usage: jot -selftest")
		os.Exit(2)
	}
	dir, err := os.MkdirTemp("", "jot")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "notes.txt")
	ts := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, note := range []string{"first", "second"} {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			panic(err)
		}
		_, err = fmt.Fprintf(f, "%s %s\n", ts.Format(time.RFC3339), note)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			panic(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	fmt.Print(string(b))
}
