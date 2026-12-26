package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"time"
)

type T struct {
	A []time.Duration
	B map[string]*url.URL
	C [2]time.Month
	D *time.Time
	E []*strconv.NumError
	F map[time.Month]url.Values
	G chan time.Time
	H func(time.Duration) error
	I []url.Values
}

func main() {
	_, err := strconv.Atoi("x")
	fmt.Println(reflect.TypeOf(err) == reflect.TypeFor[*strconv.NumError](), reflect.TypeOf(err) == reflect.TypeOf(&strconv.NumError{}))
	e := json.Unmarshal([]byte("{"), new(int))
	fmt.Println(reflect.TypeOf(e) == reflect.TypeFor[*json.SyntaxError]())
	u, _ := url.Parse("http://x")
	t := reflect.TypeFor[T]()
	want := []reflect.Type{
		reflect.TypeOf([]time.Duration{}), reflect.TypeOf(map[string]*url.URL{"a": u}), reflect.TypeOf([2]time.Month{}),
		reflect.TypeOf(new(time.Time)), reflect.TypeOf([]*strconv.NumError{}), reflect.TypeOf(map[time.Month]url.Values{}),
		reflect.TypeOf(make(chan time.Time)), reflect.TypeOf(func(time.Duration) error { return nil }), reflect.TypeOf([]url.Values{}),
	}
	for i, w := range want {
		fmt.Println(t.Field(i).Name, t.Field(i).Type == w, w)
	}
	fmt.Println(reflect.TypeOf(u) == t.Field(1).Type.Elem(), reflect.PointerTo(reflect.TypeOf(*u)) == reflect.TypeOf(u), reflect.SliceOf(reflect.TypeOf(u)) == reflect.TypeOf([]*url.URL{}))
}
