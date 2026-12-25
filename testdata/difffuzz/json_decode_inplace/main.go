// Decoding writes into the target's existing storage: fields the input
// leaves out keep their values, and pointers, maps and slices that share
// that storage see the result.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
)

type In struct{ A, B int }
type E struct{ X, Y int }
type R struct {
	ID  int
	In  In
	P   *In
	M   map[string]int
	Arr [3]int
	E
	Any any
	S   fmt.Stringer
}
type Str struct{ V int }

func (s *Str) String() string { return fmt.Sprint("str", s.V) }

func off(s string, v any) {
	err := json.Unmarshal([]byte(s), v)
	var t *json.UnmarshalTypeError
	if errors.As(err, &t) {
		fmt.Println(t.Offset, t)
	} else {
		fmt.Println(err)
	}
}

type MA map[string]int
type SA []int

func main() {
	r := R{ID: 1, In: In{1, 2}, P: &In{3, 4}, M: map[string]int{"a": 1}, Arr: [3]int{7, 8, 9}, E: E{5, 6}}
	id, in, inb, p, m, el, x := &r.ID, &r.In, &r.In.B, r.P, r.M, &r.Arr[1], &r.X
	off(`{"ID":10,"In":{"B":20},"P":{"A":30},"M":{"b":2},"Arr":[70,80],"X":50}`, &r)
	fmt.Println(*id, *in, *inb, *p, m, *el, *x)
	fmt.Println(r.P == p, id == &r.ID, r.ID, r.In, *r.P, r.M, r.Arr, r.E)
	*id, *inb, *el = 100, 200, 300
	fmt.Println(r.ID, r.In.B, r.Arr)

	str := &Str{1}
	r.S = str
	r.Any = &In{1, 1}
	any0 := r.Any.(*In)
	off(`{"S":{"V":9},"Any":{"B":9}}`, &r)
	fmt.Println(str.V, *any0, r.Any == any(any0))
	off(`{"S":null,"Any":null}`, &r)
	fmt.Println(r.S, r.Any)
	r.Any = In{1, 1}
	off(`{"Any":{"B":9}}`, &r)
	fmt.Println(r.Any)
	off(`{ "S" :   "x"}`, &r)
	off(`{ "S" :   {"a":1}}`, &r)
	off(`{ "S" :   [1]}`, &r)
	off(`{ "S" :   1}`, &r)

	mm := MA{"a": 1}
	ma := mm
	off(`{"b":2}`, &mm)
	fmt.Println(ma, mm)
	off(`null`, &mm)
	fmt.Println(ma, mm == nil)
	sa := make(SA, 2, 5)
	sb := sa[:5]
	off(`[1,2,3]`, &sa)
	fmt.Println(sa, sb, cap(sa))
	fmt.Printf("%T %T\n", sa, mm)
	arr := [2][2]int{{1, 2}, {3, 4}}
	off(`[[5],[6,7]]`, &arr)
	fmt.Println(arr)
	ss := []string{"a", "b"}
	off(`["x",null,3,"y"]`, &ss)
	fmt.Println(ss, len(ss))
	nest := [][]int{{1, 2, 3}, {4}}
	n0 := nest[0]
	off(`[[9],[8,8]]`, &nest)
	fmt.Println(nest, n0)
	mp := map[string]*In{"a": {1, 2}}
	mp0 := mp["a"]
	off(`{"a":{"B":5}}`, &mp)
	fmt.Println(*mp0, *mp["a"])
	ms := map[string][]int{"a": {1, 2}}
	ms0 := ms["a"]
	off(`{"a":[5]}`, &ms)
	fmt.Println(ms0, ms)
	pp := &p
	off(`{"A":77}`, pp)
	fmt.Println(*p, r.P.A)
	st := []In{{1, 2}, {3, 4}}
	s0 := &st[0]
	off(`[{"A":9}]`, &st)
	fmt.Println(*s0, st, st[:2])
	off(`[{"A":1},{"B":1}]`, &st)
	fmt.Println(st)
	anon := struct {
		L []struct{ N string } `json:"l"`
		B int64                `json:"b,string"`
	}{}
	off(`{"l":[{"N":"a"},{"N":1}]}`, &anon)
	off(`{ "b" : "x1"}`, &anon)
	off(`{ "b" : 12}`, &anon)
	fmt.Println(anon)
	var i8 map[int8]string
	off(`{ "1":"a", "300" : "b"}`, &i8)
	off(` { "1": 5 }`, &i8)
	off("\n\n [1, 2, true]", &sa)
	copyR := r
	off(`{"ID":5,"In":{"A":6}}`, &r)
	fmt.Println(copyR.ID, copyR.In, r.ID, r.In)
	bs := make([]byte, 5, 10)
	bk := bs
	off(`"YWJj"`, &bs)
	fmt.Println(bs, bk, cap(bs))
	off(`[1,2]`, &bs)
	fmt.Println(bs, bk)
	slicesInPlace()
}

func check(err error) {
	if err != nil {
		fmt.Println(err)
	}
}

type El struct{ B int }

func slicesInPlace() {
	s := []int{9, 9, 9}
	b := s
	check(json.Unmarshal([]byte(`[1]`), &s))
	fmt.Println(len(s), cap(s), s[:3], b)
	check(json.Unmarshal([]byte(`[4,5,6,7]`), &s))
	fmt.Println(s, b)
	ins := []El{{1}, {2}}
	check(json.Unmarshal([]byte(`[{},{"B":5},{}]`), &ins))
	fmt.Println(ins)
	ins = ins[:0]
	check(json.Unmarshal([]byte(`[{}]`), &ins))
	fmt.Println(ins, len(ins))
	ps := []*El{{1}, {2}}
	p0 := ps[0]
	check(json.Unmarshal([]byte(`[{"B":7}]`), &ps))
	fmt.Println(p0.B, len(ps))
	ar := [3]int{9, 9, 9}
	check(json.Unmarshal([]byte(`[1]`), &ar))
	fmt.Println(ar)
	check(json.Unmarshal([]byte(`[1,2,3,4]`), &ar))
	fmt.Println(ar)
	s = []int{1, 2}
	check(json.Unmarshal([]byte(`[]`), &s))
	fmt.Println(s == nil, len(s), cap(s))
	var ns []int
	check(json.Unmarshal([]byte(`[]`), &ns))
	fmt.Println(ns == nil, len(ns))
	st := struct{ S []string }{S: make([]string, 1, 4)}
	keep := st.S
	check(json.Unmarshal([]byte(`{"S":["a","b"]}`), &st))
	fmt.Println(st.S, keep, cap(st.S))
	var bs = []byte("hello")
	kb := bs
	check(json.Unmarshal([]byte(`"YWI="`), &bs))
	fmt.Println(string(bs), string(kb))
	an := []any{map[string]any{"a": 1}, 2}
	check(json.Unmarshal([]byte(`[{"b":2}]`), &an))
	fmt.Println(an)
	x := El{3}
	an = []any{&x}
	check(json.Unmarshal([]byte(`[{"B":8}]`), &an))
	fmt.Println(x, len(an), an[0] == any(&x))
	mv := map[string]El{"a": {1}}
	check(json.Unmarshal([]byte(`{"a":{}, "b":{"B":2}}`), &mv))
	fmt.Println(mv)

	// capacities follow append's growth
	for _, s := range []string{"[]", "[1]", "[1,2,3]", "[1,2,3,4,5]"} {
		var a []int
		var b []int8
		var c []*int
		check(json.Unmarshal([]byte(s), &a))
		check(json.Unmarshal([]byte(s), &b))
		check(json.Unmarshal([]byte(s), &c))
		fmt.Println(s, cap(a), cap(b), cap(c))
	}
}
