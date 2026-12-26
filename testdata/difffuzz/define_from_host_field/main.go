// A := variable bound to a struct field has the declared type of the field,
// host structs included: a later unnamed value converts to it.
package main

import (
	"errors"
	"fmt"
	"go/scanner"
	"net"
	"net/http"
	"net/url"
)

type W struct {
	*net.IPNet
	Name string
}
type S []string

func (s S) Len() int { return len(s) }

type H struct {
	S S
	A any
	N net.IPMask
}

func mk() H            { return H{S: S{"a"}, A: S{"b"}, N: net.IPMask{1, 2}} }
func mkp() (*H, error) { h := mk(); return &h, nil }

// Mask of Hides is the method, not the promoted field.
type Hides struct{ *net.IPNet }

func (Hides) Mask() string { return "method" }

// Shallow reaches Mask through a host embed at depth 1 and a script field
// at depth 2.
type Shallow struct {
	Deep
	net.IPNet
}
type Deep struct{ Deeper }
type Deeper struct{ Mask S }

// Ring and Other embed each other: a search by value never ends.
type Ring struct {
	*Ring2
	*Other
}
type Ring2 struct {
	*Ring
	*Other
}
type Other struct {
	*Ring
	*Ring2
}

func (*Ring) Run() string { return "run" }

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("PANIC", r)
		}
	}()
	fmt.Print(name, ": ")
	f()
}

var gm = (&net.IPNet{Mask: net.IPMask{1, 2, 3, 4}}).Mask

func main() {
	_, n, _ := net.ParseCIDR("10.0.0.0/8")
	try("field", func() { m := n.Mask; m = []byte{1, 2, 3, 4}; fmt.Println(m.String()) })
	try("call result", func() { s := mk().S; s = []string{"x", "y"}; fmt.Println(s.Len()) })
	try("script pointer", func() { h, _ := mkp(); s := h.S; s = []string{"x", "y"}; fmt.Println(s.Len()) })
	try("host type in script struct", func() { h, _ := mkp(); s := h.N; s = []byte{4, 5}; fmt.Println(s.String()) })
	try("interface in script struct", func() { h, _ := mkp(); s := h.A; s = []string{"x", "y"}; fmt.Printf("%T\n", s) })
	try("element's field", func() {
		ns := []*net.IPNet{n}
		m := ns[0].Mask
		m = []byte{1, 2, 3, 4}
		fmt.Println(m.String())
	})
	try("header and values", func() {
		r, _ := http.NewRequest("GET", "http://a/?x=1", nil)
		h := r.Header
		h = map[string][]string{"A": {"1"}}
		fmt.Println(h.Get("a"))
		q := r.URL.Query()
		q = map[string][]string{"A": {"1"}}
		fmt.Println(q.Get("A"))
		b := r.Body
		b = http.NoBody
		fmt.Println(b)
	})
	try("promoted", func() { w := W{n, "x"}; m := w.Mask; m = []byte{1, 2, 3, 4}; fmt.Println(m.String()) })
	try("through an embed", func() { w := []W{{n, "x"}}; m := w[0].IPNet.Mask; m = []byte{1, 2, 3, 4}; fmt.Println(m.String()) })
	try("two at once", func() {
		x, y := n.IP, n.Mask
		x, y = []byte{1, 2, 3, 4}, []byte{255, 0, 0, 0}
		fmt.Println(x.String(), y.String())
	})
	try("interface field", func() {
		ue := &url.Error{Err: scanner.ErrorList{}}
		e := ue.Err
		e = errors.New("z")
		fmt.Println(e)
		e = scanner.ErrorList{}
		fmt.Printf("%T\n", e)
	})
	try("package var", func() { gm = []byte{255, 0, 0, 0}; fmt.Println(gm.String()) })
	try("captured", func() {
		m := (n.Mask)
		f := func() string { return m.String() }
		m = []byte{1, 2, 3, 4}
		fmt.Println(f())
	})
	try("loop", func() {
		for i := 0; i < 2; i++ {
			m := n.Mask
			fmt.Println(m.String())
			m = []byte{1, 2, 3, byte(i)}
			fmt.Println(m.String())
		}
	})
	try("assert", func() {
		el := scanner.ErrorList{{Msg: "x"}}
		ue := &url.Error{Err: el}
		var ok bool
		if es := ue.Err; es != nil {
			es = net.ErrClosed
			_, ok = es.(scanner.ErrorList)
		}
		fmt.Println(ok)
	})
	try("nil field", func() {
		var z net.IPNet
		m := z.Mask
		fmt.Println(m == nil, m.String())
		m = []byte{1, 2, 3, 4}
		fmt.Println(m.String())
	})
	try("range", func() {
		q := []net.IP{{1, 2, 3, 4}}
		for _, ip := range q {
			ip = []byte{4, 3, 2, 1}
			fmt.Println(ip.String())
		}
	})
	try("var and if", func() {
		var m = n.Mask
		m = []byte{1, 2, 3, 4}
		fmt.Println(m.String())
		if k := n.IP; true {
			k = nil
			fmt.Printf("%T %v\n", k, k.String())
		}
	})
	try("method over field", func() {
		f := Hides{n}.Mask
		f = func() string { return "ok " + f0 }
		fmt.Println(f())
	})
	try("shallowest", func() {
		m := Shallow{Deep{Deeper{S{"a"}}}, *n}.Mask
		m = []byte{1, 2, 3, 4}
		fmt.Println(m.String())
	})
	try("cycle", func() {
		r, r2, o := &Ring{}, &Ring2{}, &Other{}
		r.Ring2, r.Other = r2, o
		r2.Ring, r2.Other = r, o
		o.Ring, o.Ring2 = r, r2
		run := r.Run
		fmt.Println(run())
		run = func() string { return "ran" }
		fmt.Println(run())
	})
}

var f0 = "func"
