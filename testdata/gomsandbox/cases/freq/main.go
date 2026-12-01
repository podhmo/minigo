package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
)

func main() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Split(bufio.ScanWords)
	m := map[string]int{}
	for sc.Scan() {
		w := strings.ToLower(strings.Trim(sc.Text(), ".,!"))
		m[w]++
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
	type kv struct {
		k string
		v int
	}
	var xs []kv
	for k, v := range m {
		xs = append(xs, kv{k, v})
	}
	sort.Slice(xs, func(i, j int) bool {
		if xs[i].v == xs[j].v {
			return xs[i].k < xs[j].k
		}
		return xs[i].v > xs[j].v
	})
	for _, x := range xs {
		fmt.Printf("%6d %s\n", x.v, x.k)
	}
}
