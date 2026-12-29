package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type S string
type I int
type F float32

func (F) MarshalJSON() ([]byte, error) { return []byte(`"f"`), nil }

func try(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
	b, err = json.MarshalIndent(v, "", " ")
	fmt.Println(string(b), err)
	fmt.Println(json.NewEncoder(os.Stdout).Encode(v))
}

type enc interface{ Encode(any) error }

func main() {
	x := 3
	s := "p"
	var np *int
	for _, v := range []any{1, "a", "<b>", 1.5, float32(0.1), uint8(3), true, 'r', S("s"), I(4), F(1), nil, &x, &s, np, json.Number("12"), json.RawMessage(`{"a":1}`), []byte("hi"), []string(nil), [2]int{1, 2}, map[int]string{1: "x"}, complex(1, 2)} {
		try(v)
	}
	e := json.NewEncoder(os.Stdout)
	fmt.Println(e.Encode(1), e.Encode("a"), e.Encode(1.5), e.Encode(uint64(1<<63)), e.Encode(true), e.Encode(x), e.Encode(S("q")))
	var i enc = e
	fmt.Println(i.Encode("a"), i.Encode(2))
	f := e.Encode
	fmt.Println(f("a"), f(I(2)))
	b, err := json.Marshal("a")
	fmt.Println(string(b), err)
}
