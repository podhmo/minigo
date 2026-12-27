// The same for a package variable of another package, and sync.Map and
// atomic.Pointer keyed by channels and nils of differently declared variables.
package main

import (
	"fmt"
	"github.com/podhmo/minigo/testdata/difffuzz/methodvalue_pkgvar_sync_keys/p"
	"sync"
	"sync/atomic"
)

type hold struct {
	t *p.T
	l []p.N
}

func local() {
	a, b := &p.T{}, &p.T{}
	x := a
	inc := x.N.Inc
	x = b
	inc()
	h := &hold{t: a, l: []p.N{0}}
	i2 := h.t.N.Inc
	i3 := h.l[0].Inc
	old := h.l
	h.t, h.l = b, []p.N{5}
	i2()
	i3()
	h2 := []*p.T{a}
	i4 := h2[0].N.Inc
	h2[0] = b
	i4()
	fmt.Println(a.N, b.N, old, h.l)
}

type C chan int

func main() {
	a := p.P
	inc := p.P.N.Inc
	p.P = &p.T{}
	inc()
	fmt.Println(a.N, p.P.N)
	l := p.L
	i := 1
	inc = p.L[i].Inc
	p.L = []p.N{9, 9}
	i = 0
	inc()
	fmt.Println(l, p.L)
	vq, vl := p.V.Q, p.V.L
	i1, i2, i3 := p.V.Q.N.Inc, p.V.L[0].Inc, p.V.N.Inc
	p.V.Q, p.V.L = &p.T{}, []p.N{3}
	i1()
	i2()
	i3()
	fmt.Println(vq.N, vl, p.V.Q.N, p.V.L, p.V.N)
	func() {
		b := p.P
		defer p.P.N.Inc()
		p.P = &p.T{}
		defer func() { fmt.Println("defer", b.N) }()
	}()
	local()

	c := make(C)
	var x chan int = c
	var y chan int = c
	var m sync.Map
	m.Store(x, 1)
	m.Store(c, 2)
	fmt.Println(m.Load(y))
	fmt.Println(m.Load(c))
	mm := map[any]int{x: 1, c: 2}
	fmt.Println(mm[y], mm[c], len(mm))

	var ap atomic.Pointer[p.T]
	var o *p.T
	fmt.Println(ap.CompareAndSwap(o, a), ap.Load() == a, ap.CompareAndSwap(a, o), ap.Load() == nil, ap.CompareAndSwap(nil, a))
	var av atomic.Value
	fmt.Println(av.CompareAndSwap(nil, o), av.CompareAndSwap(o, a), av.Load() == any(a))
	var b2 atomic.Pointer[p.T]
	b2.Store(nil)
	fmt.Println(b2.CompareAndSwap(o, a), b2.Swap(nil) == a, b2.CompareAndSwap(o, a))
	b2.Store(o)
	z := b2.Swap(a)
	fmt.Println(z == nil, b2.Swap(o) == a, b2.Load() == nil, b2.Load() == o)
	fmt.Printf("%v\n", b2.Load())
}
