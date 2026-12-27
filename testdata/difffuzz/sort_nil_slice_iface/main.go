package main

import (
	"fmt"
	"sort"
)

type infos []int

type anyInfos interface{ len() int }

func (i infos) len() int { return len(i) }

func read() (infos, error) { return nil, nil }

func plain() ([]int, error) { return nil, nil }

func main() {
	var d anyInfos
	{
		var list infos
		list, _ = read()
		d = list
	}
	sort.Slice(d, func(i, j int) bool { return i < j })
	{
		var list infos
		list, _ = plain()
		d = list
	}
	sort.Slice(d, func(i, j int) bool { return i < j })
	sort.SliceStable(d, func(i, j int) bool { return i < j })
	fmt.Println(d.len(), sort.SliceIsSorted(d, func(i, j int) bool { return i < j }))
	var x any = infos(nil)
	sort.Slice(x, nil)
}
