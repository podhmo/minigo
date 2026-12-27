package v

type N int

func (n *N) I() { *n++ }

type T struct {
	C N
	L []N
	P *T
	A [2]N
	M map[string]*T
}

var V = T{L: make([]N, 2), P: &T{L: make([]N, 1)}, M: map[string]*T{"a": {}}}
var L = make([]N, 2)
var TS = make([]T, 2)
var S N
var A [2]N

func G() *T { return &V }
