// Two interfaces that hold the same pointer to a host struct are equal, and
// JSON decodes base64 into a *[]T with T = uint8.
package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

type TMU interface{ MarshalText() ([]byte, error) }

type Sl[T any] struct{ slice *[]T }

func (i *Sl[T]) Set(s string) {
	if dest, ok := any(i.slice).(*[]uint8); ok {
		fmt.Printf("%T\n", dest)
		fmt.Println(json.Unmarshal([]byte(s), dest), *dest)
	}
}
func N[T any](v ...T) *Sl[T] { return &Sl[T]{slice: &v} }

func main() {
	tm := time.Date(2025, 1, 2, 3, 4, 5, 6, time.UTC)
	p := &tm
	var a, b any = p, p
	fmt.Println(a == b, a == any(p), p == a, any(&tm) == a)
	d := TMU(&tm)
	fmt.Println(any(&tm) == any(d), d == TMU(p))
	u := &url.URL{}
	fmt.Println(any(u) == any(u))
	m := map[any]int{p: 1}
	fmt.Println(m[&tm], m[d])
	N[uint8](1).Set(`"AID/"`)
	N(uint8(1)).Set(`"AID/"`)
}
