package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: pick TEXT")
		os.Exit(2)
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, os.Args[1]) {
			fmt.Println(line)
		}
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
}
