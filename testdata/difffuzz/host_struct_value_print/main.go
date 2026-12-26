// A host struct held by value prints as a struct and offers only the methods
// of the value type; a pointer to it prints and asserts as a pointer.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
)

type S interface{ String() string }

type W struct {
	A net.TCPAddr
	P *net.TCPAddr
	E any
	U image.Point
}

func try(n string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("PANIC", r)
		}
	}()
	fmt.Print(n, ": ")
	f()
}
func main() {
	a := net.TCPAddr{Port: 3}
	n := net.IPNet{IP: net.IP{1, 2, 3, 4}, Mask: net.IPMask{255, 0, 0, 0}}
	try("val", func() { fmt.Println(a, n) })
	try("ptr", func() { fmt.Println(&n) })
	try("verbs", func() { fmt.Printf("%v|%+v|%#v|%s|%d|%T\n", a, a, a, a, a, a) })
	try("pverbs", func() { fmt.Printf("%v|%+v|%s|%T\n", &a, &a, &a, &a) })
	try("slice", func() { fmt.Println([]net.TCPAddr{a, {Port: 4}}, map[string]net.TCPAddr{"x": a}, [1]net.TCPAddr{a}) })
	try("slicev", func() { fmt.Printf("%v %+v\n", []net.TCPAddr{a}, map[string]net.TCPAddr{"x": a}) })
	try("struct", func() { fmt.Println(W{A: a, E: a}) })
	try("structv", func() { fmt.Printf("%+v\n", W{A: a, E: a}) })
	try("any", func() {
		var x any = a
		fmt.Println(x)
		fmt.Printf("%T %v\n", x, x)
		_, ok := x.(fmt.Stringer)
		fmt.Println(ok)
	})
	try("anyp", func() { var x any = &a; fmt.Println(x); _, ok := x.(fmt.Stringer); fmt.Println(ok) })
	try("deref", func() { p := &a; fmt.Println(*p, p) })
	try("sprint", func() { fmt.Println(fmt.Sprint(a), fmt.Sprintf("%v", n)) })
	try("url", func() {
		u := url.URL{Host: "h", Scheme: "s"}
		fmt.Println(u.String())
		fmt.Println(u)
		fmt.Println(&u)
		fmt.Printf("%+v\n", u)
	})
	try("userinfo", func() { fmt.Println(*url.User("x"), url.User("x")) })
	try("point", func() {
		fmt.Println(image.Pt(1, 2), &image.Point{1, 2})
		fmt.Printf("%v %+v %d\n", image.Pt(1, 2), image.Rect(1, 2, 3, 4), image.Pt(1, 2))
	})
	try("pos", func() {
		p := token.Position{Filename: "a", Line: 1, Column: 2}
		fmt.Println(p, &p)
		fmt.Printf("%+v %d\n", p, p)
	})
	try("err", func() {
		e := net.ParseError{Type: "t", Text: "x"}
		fmt.Println(e)
		fmt.Println(&e)
		fmt.Printf("%v\n", e)
	})
	try("eq", func() { p := image.Pt(1, 2); fmt.Println(p == image.Point{1, 2}, any(p) == any(image.Point{1, 2})) })
	try("dnserr", func() {
		fmt.Println(net.DNSError{Err: "x", Name: "n"})
		fmt.Println(url.Error{Op: "o", URL: "u", Err: fmt.Errorf("z")})
	})
	try("pslice", func() { fmt.Println(len(fmt.Sprint([]*net.TCPAddr{&a})) > 5) })
	try("panic", func() { panic(fmt.Sprint(a)) })
	try("errorf", func() { fmt.Println(fmt.Errorf("e %v", a)) })
	try("append", func() { fmt.Println(string(fmt.Append(nil, a)), string(fmt.Appendf(nil, "%v", a))) })
	try("println", func() { fmt.Print(a, "\n"); fmt.Print(a, a, "\n") })
	try("func", func() { f := func(xs ...any) string { return fmt.Sprintln(xs...) }; fmt.Print(f(a, &a)) })
	try("plain", func() {
		c := http.Cookie{}
		p := token.Pos(1)
		s := ast.Ident{Name: "x"}
		fmt.Println(s, &s, p)
		fmt.Printf("%+v %+v\n", image.Config{Width: 1}, &image.Config{Width: 2})
		cfg := image.Config{Width: 3}
		q := &cfg
		q.Height = 4
		fmt.Println(cfg, q, *q, &cfg, []image.Config{cfg}, c.Name == "")
		fmt.Printf("%v %+v %#v\n", &cfg, &cfg, &cfg)
	})
	try("stored", func() {
		x := image.Config{Width: 1}
		var y image.Config = x
		ys := []image.Config{x}
		w := struct{ C image.Config }{x}
		fmt.Println(&x, &y, &ys[0], &w.C, &ys, &w)
		f := func(p *image.Config) { p.Width++; fmt.Println(p, *p) }
		f(&x)
		f(&w.C)
		fmt.Println(x, w)
	})
	try("asserts", asserts)
	try("missing", func() { var x any = a; _ = x.(fmt.Stringer) })
}

func asserts() {
	a := net.TCPAddr{Port: 3}
	var x any = a
	_, ok := x.(fmt.Stringer)
	fmt.Println(ok)
	_, ok = x.(S)
	fmt.Println(ok)
	_, ok = x.(interface{ String() string })
	fmt.Println(ok)
	_, ok = x.(net.Addr)
	fmt.Println(ok)
	_, ok = any(&a).(net.Addr)
	fmt.Println(ok)
	var b bytes.Buffer
	_, ok = any(b).(io.Writer)
	fmt.Println(ok)
	_, ok = any(&b).(io.Writer)
	fmt.Println(ok)
	var mu sync.Mutex
	_, ok = any(&mu).(sync.Locker)
	fmt.Println(ok)
	switch x.(type) {
	case fmt.Stringer:
		fmt.Println("S")
	default:
		fmt.Println("d")
	}
}
