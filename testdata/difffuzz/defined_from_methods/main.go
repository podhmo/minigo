package main

import (
	"encoding/json"
	"fmt"
)

type M map[string]int

func (m M) String() string               { return "s" }
func (m M) MarshalJSON() ([]byte, error) { return []byte(`"j"`), nil }

type L []int

func (m L) String() string               { return "s" }
func (m L) MarshalJSON() ([]byte, error) { return []byte(`"j"`), nil }

type A [2]int

func (m A) String() string               { return "s" }
func (m A) MarshalJSON() ([]byte, error) { return []byte(`"j"`), nil }

type S struct{ X int }

func (m S) String() string               { return "s" }
func (m S) MarshalJSON() ([]byte, error) { return []byte(`"j"`), nil }

type plM M
type plL L
type plA A
type plS S

type H struct {
	M plM
	L plL
	A plA
	S plS
}

func main() {
	fmt.Println(plM{"a": 1}, plL{1}, plA{1, 2}, plS{3})
	fmt.Println(H{plM{"a": 1}, plL{1}, plA{1, 2}, plS{3}})
	fmt.Println([]plM{{"a": 1}}, []plL{{1}}, []plA{{1, 2}}, []plS{{3}})
	b, err := json.Marshal([]any{plM{"a": 1}, plL{1}, plA{1, 2}, plS{3}, H{plM{"a": 1}, plL{1}, plA{1, 2}, plS{3}}})
	fmt.Println(string(b), err)
	b, err = json.Marshal(&H{plM{"a": 1}, plL{1}, plA{1, 2}, plS{3}})
	fmt.Println(string(b), err)
	var h H
	h.M = plM(M{"b": 1})
	h.L = plL(L{4})
	h.A = plA(A{5, 6})
	h.S = plS(S{7})
	fmt.Println(h, h.M, h.L, h.A, h.S)
	b, err = json.Marshal(h)
	fmt.Println(string(b), err)
	mk := plL(make(L, 2))
	mk = append(mk, 1)
	mm := make(plM)
	mm["z"] = 1
	var z plA
	fmt.Println(mk, mm, z, mk[:1])
	k := map[plA]int{}
	k[plA(A{1, 2})]++
	k[plA{1, 2}]++
	fmt.Println(k)
	fmt.Println(map[string]int(M{"a": 1}), []int(L{1}), [2]int(A{1, 2}), struct{ X int }(S{1}))
}
