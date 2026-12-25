// Marshal's errors for what JSON cannot spell name the script type, and
// json.Number marshals as a number.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

type K struct{ A int }

type bad struct{}

func (bad) MarshalJSON() ([]byte, error) { return []byte("{x"), nil }

type pbad struct{}

func (*pbad) MarshalJSON() ([]byte, error) { return nil, nil }

func show(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
	var a *json.UnsupportedTypeError
	var c *json.UnsupportedValueError
	var d *json.MarshalerError
	fmt.Println(errors.As(err, &a), errors.As(err, &c), errors.As(err, &d))
	if a != nil {
		fmt.Println(a.Type)
	}
	if d != nil {
		fmt.Println(d.Type, d.Err)
	}
}

func main() {
	show(map[bool]int{true: 1})
	show(map[bool]int{})
	show(map[float64]int{1.5: 1})
	show(map[K]int{{1}: 1})
	show(map[any]int{"a": 1, 2: 3})
	show(struct{ F func() }{})
	show(struct{ F func(int) string }{})
	show([]func(){nil})
	show([]chan int{nil})
	show(map[string]chan int{"a": make(chan int)})
	show(make(<-chan string))
	show(struct {
		C chan int `json:",omitempty"`
	}{})
	show([]any{1, bad{}})
	show([]*bad{{}})
	show(&pbad{})
	show(struct{ N json.Number }{"12"})
	show([]json.Number{"1.50", "", "3"})
	show(json.Number("x"))
	show(map[string]any{"n": json.Number("5")})
	show(struct {
		N json.Number `json:",string"`
	}{"12"})
	show(map[json.Number]int{"1": 2})
	show(complex(1, 2))
	show([]any{func() {}})

	show(struct{ F float64 }{math.NaN()})
}
