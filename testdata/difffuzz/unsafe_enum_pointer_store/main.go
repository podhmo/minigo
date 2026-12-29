package main

import (
	"fmt"
	"unsafe"
)

type Label int32

func (l Label) Enum() *Label { p := new(Label); *p = l; return p }

type M struct {
	X int
	L *Label
}

func consume(p unsafe.Pointer, v uint64) {
	vp := (**int32)(p)
	if *vp == nil {
		*vp = new(int32)
	}
	**vp = int32(v)
}

func f(l *Label) { fmt.Printf("%T %v\n", l, *l) }

func main() {
	m := &M{}
	consume(unsafe.Pointer(&m.L), 5)
	fmt.Println(*m.L)
	consume(unsafe.Pointer(&m.L), 6)
	f(m.L)
	*m.L = 8
	m.L = Label(3).Enum()
	consume(unsafe.Pointer(&m.L), 9)
	f(m.L)
	*m.L = 7
	var l Label = *m.L
	fmt.Printf("%T %v %T\n", l, l, m.L)
	ms := []*M{m}
	type pt struct{ p unsafe.Pointer }
	x := *(*[]pt)(unsafe.Pointer(&ms))
	n := &M{L: Label(4).Enum()}
	x = append(x, pt{unsafe.Pointer(n)})
	*(*[]pt)(unsafe.Pointer(&ms)) = x
	for _, m := range ms {
		func(m *M) { fmt.Println(*m.L) }(m)
	}
}
