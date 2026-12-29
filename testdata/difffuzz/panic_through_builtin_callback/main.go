package main

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
)

var ex = errors.New("ex")

type R []int

func (r R) Len() int           { return len(r) }
func (r R) Less(i, j int) bool { panic(ex) }
func (r R) Swap(i, j int)      {}

func main() {
	try := func(name string, f func()) {
		defer func() { r := recover(); fmt.Println(name, r, r == any(ex)) }()
		f()
	}
	p := func(int) bool { panic(ex) }
	try("delete", func() { slices.DeleteFunc([]int{1}, p) })
	try("index", func() { slices.IndexFunc([]int{1}, p) })
	try("map", func() { strings.Map(func(rune) rune { panic(ex) }, "a") })
	try("once", func() { new(sync.Once).Do(func() { panic(ex) }) })
	try("sort", func() { sort.Sort(R{1, 2}) })
	try("sortslice", func() { sort.Slice([]int{1, 2}, func(int, int) bool { panic(ex) }) })
	try("sortfunc", func() { slices.SortFunc([]int{1, 2}, func(int, int) int { panic(ex) }) })
	try("mapdel", func() { maps.DeleteFunc(map[int]int{1: 1}, func(int, int) bool { panic(ex) }) })
	try("makefunc", func() {
		reflect.MakeFunc(reflect.TypeOf(func() {}), func([]reflect.Value) []reflect.Value { panic(ex) }).Interface().(func())()
	})
	try("makefunccall", func() {
		reflect.MakeFunc(reflect.TypeOf(func() {}), func([]reflect.Value) []reflect.Value { panic(ex) }).Call(nil)
	})
	try("fieldbyname", func() {
		reflect.TypeOf(struct{ A int }{}).FieldByNameFunc(func(string) bool { panic(ex) })
	})
	var m sync.Map
	m.Store(1, 1)
	try("range", func() { m.Range(func(k, v any) bool { panic(ex) }) })
	try("fields", func() {
		for range reflect.ValueOf(struct{ A int }{}).Fields() {
			panic(ex)
		}
	})
	try("collect", func() { slices.Collect(func(yield func(int) bool) { panic(ex) }) })
	try("oncefunc", func() { sync.OnceFunc(func() { panic(ex) })() })
	try("swapper", func() { slices.BinarySearchFunc([]int{1}, 1, func(a, b int) int { panic(ex) }) })
}
