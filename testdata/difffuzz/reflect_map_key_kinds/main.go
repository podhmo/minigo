// Map key types of every kind.
package main

import (
	"fmt"
	"reflect"
)

type K string

func main() {
	for _, m := range []any{map[int64]int{4: 1}, map[int]int{4: 1}, map[uint64]int{4: 1}, map[K]int{"a": 1}, map[any]int{"a": 1}, map[float64]int{2: 1}, map[[2]int]int{{1, 2}: 1}, map[struct{ A int }]int{{1}: 1}} {
		v := reflect.ValueOf(m)
		k := reflect.New(v.Type().Key()).Elem()
		it := v.MapRange()
		for it.Next() {
			fmt.Print(k.CanSet(), " ")
			k.SetIterKey(it)
			fmt.Println(k, k.Type())
		}
	}
}
