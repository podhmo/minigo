// Structs behind pointers that host calls return compare with script values.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"reflect"
	"time"
)

type H struct {
	T *time.Time
	U *url.URL
	S []*time.Time
	M map[string]*time.Time
}

func main() {
	w := time.Date(2016, 12, 6, 19, 9, 5, 0, time.UTC)
	var h H
	fmt.Println(json.Unmarshal([]byte(`{"T":"2016-12-06T19:09:05Z","S":["2016-12-06T19:09:05Z"],"M":{"a":"2016-12-06T19:09:05Z"}}`), &h))
	fmt.Println(*h.T == w, w == *h.T, *h.S[0] == w, *h.M["a"] == w, map[time.Time]int{w: 1}[*h.T], reflect.DeepEqual(*h.T, w), reflect.DeepEqual(h.T, &w))
	u, _ := url.Parse("http://a/b")
	v, _ := url.Parse("http://a/b")
	x := url.URL{Scheme: "http", Host: "a", Path: "/b"}
	fmt.Println(*u == *v, *u == x, x == *u, reflect.DeepEqual(*u, x), reflect.DeepEqual(u, &x), map[url.URL]int{x: 1}[*u], any(*u) == any(x))
	p := reflect.New(reflect.TypeOf(*u)).Interface().(*url.URL)
	*p = *u
	fmt.Println(*p == *u, *p == x)
	f := flag.Flag{Name: "a"}
	q := reflect.New(reflect.TypeOf(f)).Interface().(*flag.Flag)
	q.Name = "a"
	fmt.Println(q.Name, *q == f)
}
