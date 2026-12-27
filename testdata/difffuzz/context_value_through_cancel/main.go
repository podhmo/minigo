// Values of a parent context are visible through the contexts that WithTimeout
// and WithCancel make of it.
package main

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type key int

const (
	k0 key = iota
	k1
)

type sk struct{ n string }

func get(ctx context.Context) {
	fmt.Println(ctx.Value(k0), ctx.Value(k1), ctx.Value(sk{"a"}), ctx.Value("s"), ctx.Value(0))
}

func main() {
	ctx := context.WithValue(context.Background(), k0, map[string]string{"foo": "bar"})
	ctx = context.WithValue(ctx, k1, 7)
	ctx = context.WithValue(ctx, sk{"a"}, "S")
	get(ctx)
	c2, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	get(c2)
	c3 := context.WithValue(c2, "s", 1)
	get(c3)
	r, _ := http.NewRequest("GET", "/", nil)
	r = r.WithContext(ctx)
	get(r.Context())
	c4, cancel4 := context.WithTimeout(r.Context(), time.Minute)
	defer cancel4()
	get(c4)
	r = r.WithContext(c4)
	get(r.Context())
	c5, cancel5 := context.WithCancel(r.Context())
	defer cancel5()
	get(c5)
}
