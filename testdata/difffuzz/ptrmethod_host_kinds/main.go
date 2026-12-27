package main

import (
	"fmt"
	"github.com/podhmo/minigo/testdata/difffuzz/ptrmethod_host_kinds/scan"
)

type it struct {
	b scan.Bytes
	s scan.S
	m scan.M
	i scan.I
	a scan.Arr
	f scan.Fn
	t scan.Str
}
type outer struct {
	in it
	p  *it
	it
}

func mk() it {
	return it{b: scan.Bytes{97, 98, 99}, m: scan.M{"b": 3}, f: func() int { return 8 }, t: "xyz"}
}
func (z *it) run() {
	fmt.Println(z.b.A(1), z.b.B(1), z.b.C(1), z.b.D(), z.s.E())
	fmt.Println(z.m.F())
	fmt.Println(z.i.G(), z.a.H(), z.f.K(), z.t.L(), z.i)
}
func main() {
	z := mk()
	z.run()
	o := outer{in: mk(), it: mk()}
	x := mk()
	o.p = &x
	o.in.run()
	o.p.run()
	o.it.run()
	o.run()
	fmt.Println(o.b.A(0), o.in.b.C(1), o.p.i.G())
	s := []it{mk()}
	s[0].b.C(1)
	s[0].run()
	(&o.b).C(0)
	p := &o.b
	fmt.Println(p.A(0), *p)
}
