package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: jqp PATH")
		os.Exit(2)
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	cur := json.RawMessage(b)
	for _, step := range parsePath(os.Args[1]) {
		if step.index >= 0 {
			var xs []json.RawMessage
			if err := json.Unmarshal(cur, &xs); err != nil {
				fatal(err)
			}
			cur = xs[step.index]
		} else {
			var m map[string]json.RawMessage
			if err := json.Unmarshal(cur, &m); err != nil {
				fatal(err)
			}
			cur = m[step.field]
		}
	}
	fmt.Println(string(cur))
}

type step struct {
	field string
	index int
}

func parsePath(s string) []step {
	s = strings.TrimPrefix(s, ".")
	var out []step
	for _, seg := range strings.Split(s, ".") {
		parts := strings.Split(seg, "[")
		if parts[0] != "" {
			out = append(out, step{field: parts[0], index: -1})
		}
		for _, p := range parts[1:] {
			n, err := strconv.Atoi(strings.TrimSuffix(p, "]"))
			if err != nil {
				fatal(err)
			}
			out = append(out, step{index: n})
		}
	}
	return out
}
func fatal(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
