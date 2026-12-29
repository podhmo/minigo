package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

type Inner struct{ a, b int }
type Tag Inner

func (t Tag) String() string               { return fmt.Sprint("T", t.a) }
func (t Tag) MarshalText() ([]byte, error) { return []byte(t.String()), nil }

type Arr [2]int
type Arr2 Arr
type Ptr *Inner
type Ch chan int

func one(i int) (t Inner) { t.a = i; return }
func main() {
	m := map[Tag]string{Tag(one(1)): "x"}
	m[Tag(one(2))] = "y"
	m[Tag{3, 0}] = "z"
	fmt.Println(m, len(m), m[Tag{1, 0}], m[Tag(one(3))])
	delete(m, Tag{2, 0})
	fmt.Println(len(m))
	m[Tag(one(3))] += "!"
	fmt.Println(m)
	for k := range m {
		var a any = k
		_, ok := a.(Tag)
		fmt.Printf("%T %v\n", k, ok)
		act := map[Tag]int{k: 1}
		fmt.Println(act)
	}
	ks := slices.SortedFunc(maps.Keys(m), func(a, b Tag) int { return cmp.Compare(a.a, b.a) })
	fmt.Printf("%T %v\n", ks[0], ks)
	b, err := json.Marshal(m)
	fmt.Println(string(b), err)
	rv := reflect.ValueOf(m)
	for _, k := range rv.MapKeys() {
		fmt.Println(k.Type(), k.Interface().(Tag) == Tag{1, 0} || k.Interface() == any(Tag{3, 0}))
	}
	fmt.Println(rv.MapIndex(reflect.ValueOf(Tag{1, 0})))
	it := rv.MapRange()
	for it.Next() {
		fmt.Println(it.Key().Type())
	}
	am := map[Arr2]int{}
	var ar Arr
	ar[1] = 4
	am[Arr2(ar)] = 1
	am[Arr2{0, 4}]++
	for k := range am {
		fmt.Printf("%T %v\n", k, k)
	}
	fmt.Println(am)
	in := one(7)
	p := Ptr(&in)
	pm := map[Ptr]int{p: 1}
	pm[&in]++
	fmt.Println(len(pm))
	for k := range pm {
		fmt.Printf("%T %v\n", k, k == p)
	}
	c := Ch(make(chan int))
	cm := map[Ch]int{c: 1}
	for k := range cm {
		fmt.Printf("%T %v\n", k, k == c)
	}
	k := Tag(one(1))
	km := map[Tag]int{k: 1}
	k.a = 9
	fmt.Println(km, km[Tag{1, 0}])
	for q := range km {
		q.a = 5
	}
	fmt.Println(km)
	am2 := map[any]int{Tag(one(1)): 1, one(1): 2, Tag{1, 0}: 3}
	fmt.Println(len(am2), am2[Tag{1, 0}], am2[one(1)])
	type S struct {
		T Tag
		I any
	}
	sm := map[S]int{{Tag(one(1)), Tag(one(1))}: 1}
	sm[S{Tag{1, 0}, Tag{1, 0}}]++
	fmt.Println(sm)
	for k := range sm {
		fmt.Printf("%T %T\n", k.T, k.I)
	}
	var np map[Tag]int
	fmt.Println(np[Tag(one(1))])
}
