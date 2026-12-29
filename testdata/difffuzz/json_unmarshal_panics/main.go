package main

import (
	"encoding/json"
	"errors"
	"fmt"
)

type A struct{ X int }

func (*A) UnmarshalJSON([]byte) error { panic("ua") }

type B struct{ X int }

func (*B) UnmarshalText([]byte) error { panic("ub") }

type C struct{ X int }

func (*C) UnmarshalJSON([]byte) error { return errors.New("uc") }

type D struct{ X int }

func (*D) UnmarshalText([]byte) error { var m map[string]int; m["a"] = 1; return nil }

func try(s string, v any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("panic", r)
		}
	}()
	fmt.Println(json.Unmarshal([]byte(s), v))
}

func main() {
	try(`1`, &A{})
	try(`"1"`, &B{})
	try(`1`, &C{})
	try(`"1"`, &D{})
	try(`[1]`, &[]A{})
	try(`{"a":"1"}`, &map[string]B{})
	try(`{"X":1}`, &struct{ X A }{})
	try(`{"X":"1"}`, &struct{ X D }{})
	var m map[D]int
	try(`{"X":1}`, &m)
	try(`{"X":1}`, &map[string]C{})
}
