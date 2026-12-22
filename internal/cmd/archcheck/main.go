// Command archcheck checks the module's internal import graph, shared
// assets and banned references against the allow lists in
// internal/archcheck/rules.go. It is a ratchet: today the lists pin the
// current state; later phases tighten it.
//
//	go run ./internal/cmd/archcheck                # check everything
//	go run ./internal/cmd/archcheck -print         # print the live import graph in rules.go form
//	go run ./internal/cmd/archcheck -print-sizes   # print live file sizes, largest first
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/podhmo/minigo/internal/archcheck"
)

func main() {
	root := flag.String("root", ".", "module root")
	printGraph := flag.Bool("print", false, "print the live graph in rules.go form and exit")
	printSizes := flag.Bool("print-sizes", false, "print live file line counts, largest first, and exit")
	flag.Parse()

	if *printSizes {
		sizes, err := archcheck.Sizes(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "archcheck:", err)
			os.Exit(2)
		}
		var paths []string
		for p := range sizes {
			paths = append(paths, p)
		}
		sort.Slice(paths, func(i, j int) bool {
			if sizes[paths[i]] != sizes[paths[j]] {
				return sizes[paths[i]] > sizes[paths[j]]
			}
			return paths[i] < paths[j]
		})
		for _, p := range paths {
			fmt.Printf("%d\t%s\n", sizes[p], p)
		}
		return
	}

	if *printGraph {
		g, err := archcheck.Build(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "archcheck:", err)
			os.Exit(2)
		}
		var pkgs []string
		for pkg := range g {
			pkgs = append(pkgs, pkg)
		}
		sort.Strings(pkgs)
		for _, pkg := range pkgs {
			fmt.Printf("\t%q: {%s},\n", pkg, joinQuoted(g[pkg]))
		}
		return
	}
	// CheckAll shares the check list with the real-repo tests (M2-2):
	// graph, shared fields, banned calls and imports.
	violations, err := archcheck.CheckAll(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "archcheck:", err)
		os.Exit(2)
	}

	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, "archcheck:", v.Message)
		}
		os.Exit(1)
	}
	fmt.Println("archcheck: architecture checks passed")
}

func joinQuoted(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%q", s)
	}
	return out
}
