package main

import (
	"encoding/json"
	"fmt"
)

type T struct {
	A int
	B string `json:"b"`
}

func (t *T) UnmarshalJSON(b []byte) error {
	type plain T
	if err := json.Unmarshal(b, (*plain)(t)); err != nil {
		return err
	}
	t.A++
	return nil
}

func (t T) MarshalJSON() ([]byte, error) {
	type plain T
	return json.Marshal(&struct {
		plain
		C int
	}{plain(t), 7})
}

type Alias struct {
	X int
	Y []string
}

func (a *Alias) UnmarshalJSON(b []byte) error {
	type Plain Alias
	aux := struct {
		*Plain
		Y string `json:"Y"`
	}{Plain: (*Plain)(a)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	a.Y = []string{aux.Y}
	return nil
}

type L []int

func (l *L) UnmarshalJSON(b []byte) error {
	type plain L
	if err := json.Unmarshal(b, (*plain)(l)); err != nil {
		return err
	}
	*l = append(*l, 9)
	return nil
}

func name[P any](p P) string { return fmt.Sprintf("%T", p) }

func main() {
	var t T
	fmt.Println(json.Unmarshal([]byte(`{"A":1,"b":"x"}`), &t), t)
	fmt.Printf("%T %+v\n", t, t)
	b, err := json.Marshal(t)
	fmt.Println(string(b), err)
	var a Alias
	fmt.Println(json.Unmarshal([]byte(`{"X":3,"Y":"q"}`), &a), a)
	var l L
	fmt.Println(json.Unmarshal([]byte(`[1,2]`), &l), l)
	fmt.Printf("%T\n", l)
	var s struct {
		T *T
		M map[string]*Alias
	}
	fmt.Println(json.Unmarshal([]byte(`{"T":{"A":5},"M":{"k":{"X":1,"Y":"z"}}}`), &s), *s.T, *s.M["k"])
	type other T
	fmt.Println(name((*other)(&t)))
}
