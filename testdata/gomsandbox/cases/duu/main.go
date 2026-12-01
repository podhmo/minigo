package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

type entry struct {
	name string
	size int64
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	es, err := os.ReadDir(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var rows []entry
	for _, e := range es {
		rows = append(rows, entry{e.Name(), sizeOf(filepath.Join(root, e.Name()))})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].size == rows[j].size {
			return rows[i].name < rows[j].name
		}
		return rows[i].size > rows[j].size
	})
	for _, r := range rows {
		fmt.Printf("%d %s\n", r.size, r.name)
	}
}
func sizeOf(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
