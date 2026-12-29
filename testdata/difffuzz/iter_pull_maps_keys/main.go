package main

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
)

func main() {
	n, stop := iter.Pull(maps.Keys(map[string]int{"a": 1}))
	fmt.Println(n())
	stop()
	n, stop = iter.Pull(strings.SplitSeq("a,b", ","))
	fmt.Println(n())
	stop()
	m, stop := iter.Pull2(slices.All([]string{"x"}))
	fmt.Println(m())
	stop()
}
