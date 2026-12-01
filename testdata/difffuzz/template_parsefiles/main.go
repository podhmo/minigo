package main

import (
	"fmt"
	htmlpkg "html/template"
	"os"
	"path/filepath"
	textpkg "text/template"
)

func main() {
	dir, err := os.MkdirTemp("", "template-parsefiles")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "hello.tmpl")
	if err := os.WriteFile(path, []byte("hello {{.}}"), 0o644); err != nil {
		panic(err)
	}
	t, err := textpkg.ParseFiles(path)
	if err != nil {
		fmt.Println(err)
		return
	}
	if err := t.Execute(os.Stdout, "text"); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println()
	h, err := htmlpkg.ParseFiles(path)
	if err != nil {
		fmt.Println(err)
		return
	}
	if err := h.Execute(os.Stdout, "<html>"); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println()
}
