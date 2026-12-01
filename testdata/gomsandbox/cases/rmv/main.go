package main

import (
	"fmt"
	"os"
	"regexp"
)

func main() {
	args := os.Args[1:]
	execMode := false
	if len(args) > 0 && args[0] == "-x" {
		execMode = true
		args = args[1:]
	}
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: rmv [-x] PATTERN REPL FILE...")
		os.Exit(2)
	}
	re, err := regexp.Compile(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, path := range args[2:] {
		next := re.ReplaceAllString(path, args[1])
		if execMode && next != path {
			if err := os.Rename(path, next); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Printf("renamed %s -> %s\n", path, next)
		} else if next == path {
			fmt.Printf("skip    %s\n", path)
		} else {
			fmt.Printf("rename  %s -> %s\n", path, next)
		}
	}
	if !execMode {
		fmt.Println("dry-run. pass -x to execute")
	}
}
