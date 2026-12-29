package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type T struct {
	A    int    `json:"a"`
	Name string `json:"name"`
	Kids []T    `json:"kids,omitempty"`
}

func (t T) MarshalJSON() ([]byte, error) {
	type plain T
	return json.Marshal(plain(t))
}

type U struct {
	A int
	B []*U `json:",omitempty"`
}

func (u *U) MarshalJSON() ([]byte, error) {
	type plain U
	return json.Marshal(&struct {
		plain
		X string
	}{plain(*u), "x"})
}

type V struct{ A int }

func (u *V) MarshalJSON() ([]byte, error) {
	type plain V
	return json.Marshal(&struct {
		P plain
		Q *plain
		R []plain
		S map[string]*plain
		T any
	}{plain(*u), (*plain)(u), []plain{plain(*u)}, map[string]*plain{"k": (*plain)(u)}, (*plain)(u)})
}

type emb struct{ s string }

func (e emb) MarshalJSON() ([]byte, error) { return []byte(`"emb` + e.s + `"`), nil }

type W struct {
	emb
	A int
}

func (w *W) MarshalJSON() ([]byte, error) {
	type plain W
	return json.Marshal((*plain)(w))
}

type G[K comparable] struct {
	K K `json:"k"`
	N *G[K]
}

func (g *G[K]) MarshalJSON() ([]byte, error) {
	type plain G[K]
	return json.Marshal((*plain)(g))
}

type Emb2 struct{ T2 }
type T2 struct{ Z int }

func (e *Emb2) MarshalJSON() ([]byte, error) {
	type plain Emb2
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetIndent("", " ")
	err := enc.Encode((*plain)(e))
	return []byte(sb.String()), err
}

func main() {
	show := func(x any) {
		b, err := json.Marshal(x)
		fmt.Println(string(b), err)
	}
	t := T{1, "n", []T{{A: 2}}}
	show(t)
	show(&t)
	show([]T{t})
	show(&U{1, []*U{{A: 2}}})
	show(&V{3})
	show(&W{emb{"!"}, 1})
	show(&G[string]{"k", &G[string]{K: "l"}})
	show(&Emb2{T2{4}})
}
