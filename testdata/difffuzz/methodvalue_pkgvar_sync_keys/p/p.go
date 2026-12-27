package p

type N int

func (n *N) Inc() { *n++ }

type T struct {
	N N
	L []N
	Q *T
}

var P = &T{}
var L = []N{0, 0}
var V = T{L: []N{0}, Q: &T{}}
