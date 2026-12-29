// Ranging over a map visits the entries under a complex NaN and the like.
package main

import (
	"fmt"
	"math"
	"reflect"
)

type S struct{ a any }

func next(m any) {
	src := reflect.ValueOf(m)
	it := src.MapRange()
	fmt.Println(src.Len(), it.Next(), it.Next())
	n := 0
	for range src.MapKeys() {
		n++
	}
	fmt.Println(n)
}

func main() {
	for _, key := range []any{math.NaN(), [1]float64{math.NaN()}, complex(math.NaN(), 0), S{math.NaN()}} {
		next(map[any]int{key: 1})
	}
	next(map[S]int{{math.NaN()}: 1})
	next(map[complex128]int{complex(math.NaN(), 0): 1})
	next(map[[1]float64]int{{math.NaN()}: 1})
	n := 0
	for k, v := range map[S]int{{math.NaN()}: 1, {2}: 4} {
		_ = k
		n += v
	}
	fmt.Println(n)
	m := map[S]int{{math.NaN()}: 1}
	for k := range m {
		m[k] = 3
		delete(m, k)
	}
	fmt.Println(len(m) >= 1)
	clear(m)
	fmt.Println(len(m))
}
