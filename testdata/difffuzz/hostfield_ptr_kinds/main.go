package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"image/color"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type T struct {
	http.Server
	mu sync.Mutex
}
type E1 struct{}

func (E1) Error() string        { return "e1" }
func (E1) Is(target error) bool { return target == errX }
func (E1) As(target any) bool {
	if p, ok := target.(*string); ok {
		*p = "as"
		return true
	}
	return false
}

var errX = errors.New("x")

type E2 struct{ E1 }
type E3 struct{ *E1 }

func add(p *uint8, d uint8) { *p += d }
func swap[T any](a, b *T)   { *a, *b = *b, *a }

func main() {
	var t T
	p := &t.Addr
	*p = "a"
	fmt.Println(t.Addr, *p, len(*p))
	d := &t.ReadTimeout
	*d = time.Second
	fmt.Println(t.ReadTimeout, *d, d.String())
	fmt.Printf("%T %v\n", d, *d)
	t.Server = http.Server{Addr: "b"}
	fmt.Println(*p, t.Addr)
	c := color.RGBA{1, 2, 3, 4}
	add(&c.R, 254)
	add(&c.R, 2)
	fmt.Println(c)
	swap(&c.G, &c.B)
	fmt.Println(c)
	ps := []*uint8{&c.R, &c.G, &c.B}
	for i, p := range ps {
		*p = uint8(i * 10)
	}
	fmt.Println(c, *ps[2])
	cs := []color.RGBA{{1, 1, 1, 1}, {2, 2, 2, 2}}
	for i := range cs {
		q := &cs[i].A
		*q *= 3
	}
	fmt.Println(cs)
	u, _ := url.Parse("http://h/p")
	h := &u.Host
	u2 := u
	u = &url.URL{Host: "other"}
	*h = "zz"
	fmt.Println(u2.Host, u.Host)
	ip := net.TCPAddr{Port: 1}
	port := &ip.Port
	*port++
	fmt.Println(ip.Port, fmt.Sprint(*port), *port == 2)
	var x any = *port
	_, ok := x.(int)
	fmt.Println(ok)
	n := xml.Name{Space: "s", Local: "l"}
	l := &n.Local
	*l += "x"
	fmt.Println(n, *l)
	fmt.Println(errors.Is(E1{}, errX), errors.Is(E2{}, errX), errors.Is(E3{&E1{}}, errX), errors.Is(E1{}, errors.New("q")))
	fmt.Println(errors.Is(fmt.Errorf("w: %w", E1{}), errX))
	m := map[string]*string{"a": &n.Space}
	*m["a"] = "ns"
	fmt.Println(n.Space)
	st := struct{ P *string }{&n.Space}
	*st.P = "nt"
	fmt.Println(n.Space, &n.Space == st.P, &n.Space == &n.Local)
	f := func() *string { return &n.Space }
	*f() = "f"
	fmt.Println(n)
	cp := n
	*l = "changed"
	fmt.Println(cp, n)
	defer func() { fmt.Println(recover() != nil) }()
	var np *url.URL
	_ = &np.Host
}
