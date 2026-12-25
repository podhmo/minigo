// A variable declared with := or an untyped var keeps the named type of its
// initial value when an unnamed value is stored later, and an interface-typed
// one does not.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
)

type B []byte

func (b B) Hi() string { return fmt.Sprint("hi ", len(b)) }

func mk() B                { return B("abc") }
func two() (B, error)      { return B("ab"), nil }
func i8() int8             { return 1 }
func anyv() any            { return B("x") }
func ints() sort.IntSlice  { return sort.IntSlice{3, 1} }
func raw() json.RawMessage { return json.RawMessage("1") }

type S struct{ F B }

func (s S) M() B { return s.F }

var g = mk()
var gip = net.ParseIP("1.2.3.4")

func try(n string, f func()) {
	fmt.Print(n, ": ")
	defer func() {
		if e := recover(); e != nil {
			fmt.Println(n, "PANIC", e)
		}
	}()
	f()
}

func main() {
	try("host", func() {
		ip := net.ParseIP("1.2.3.4")
		ip = []byte{4, 3, 2, 1}
		fmt.Println(ip.String())
		fmt.Printf("%T\n", ip)
	})
	try("hostn", func() {
		ip, n, err := net.ParseCIDR("1.2.3.4/8")
		ip = []byte{4, 3, 2, 1}
		fmt.Println(ip.String(), n, err)
	})
	try("mk", func() { b := mk(); b = []byte("zz"); fmt.Println(b.Hi()) })
	try("var", func() { var b = mk(); b = []byte("zz"); fmt.Println(b.Hi()) })
	try("i8", func() { x := i8(); x = 100; x += 100; fmt.Printf("%v %T\n", x, x) })
	try("any", func() { x := anyv(); x = []byte("q"); fmt.Printf("%T\n", x) })
	try("ints", func() { x := ints(); x = []int{2, 1}; x.Sort(); fmt.Printf("%v %T\n", x, x) })
	try("raw", func() { x := raw(); x = []byte("12"); s, e := x.MarshalJSON(); fmt.Println(string(s), e) })
	try("method", func() { x := S{}.M(); x = []byte("12"); fmt.Println(x.Hi()) })
	try("field", func() { s := S{B("a")}; x := s.F; x = []byte("12"); fmt.Println(x.Hi()) })
	try("ident", func() { a := mk(); x := a; x = []byte("12"); fmt.Println(x.Hi()) })
	try("index", func() { a := []B{B("a")}; x := a[0]; x = []byte("12"); fmt.Println(x.Hi()) })
	try("range", func() {
		for _, x := range []B{B("a")} {
			x = []byte("12")
			fmt.Println(x.Hi())
		}
	})
	try("map", func() { x, ok := map[int]B{1: B("a")}[1]; x = []byte("12"); fmt.Println(x.Hi(), ok) })
	try("chan", func() { c := make(chan B, 1); c <- B("a"); x := <-c; x = []byte("12"); fmt.Println(x.Hi()) })
	try("lit", func() { x := func() B { return nil }(); x = []byte("12"); fmt.Println(x.Hi()) })
	try("nil", func() { x := net.ParseIP("zz"); x = []byte{1, 2, 3, 4}; fmt.Println(x.String()) })
	try("mask", func() { x := net.CIDRMask(8, 32); x = []byte{255, 0, 0, 0}; fmt.Println(x.Size()) })
	try("cap", func() { x := net.ParseIP("1.2.3.4"); func() { x = []byte{1, 2, 3, 4} }(); fmt.Println(x.String()) })
	try("g", func() { g = []byte("zz"); fmt.Println(g.Hi()) })
	try("gip", func() { gip = []byte{1, 2, 3, 4}; fmt.Println(gip.String()) })
	try("deref", func() { a := mk(); p := &a; x := *p; x = []byte("12"); fmt.Println(x.Hi()) })
	try("hm", func() { a := net.ParseIP("1.2.3.4"); x := a.To4(); x = []byte{1, 2, 3, 4}; fmt.Println(x.String()) })
	try("if", func() {
		if x := mk(); true {
			x = []byte("1")
			fmt.Println(x.Hi())
		}
	})

	try("tworet", func() { b, err := two(); b = []byte("zz"); fmt.Println(b.Hi(), err) })
	try("nilt", func() {
		x := net.ParseIP("zz")
		fmt.Printf("%T %v\n", x, x == nil)
		x = nil
		x = []byte{1, 2, 3, 4}
		fmt.Printf("%T\n", x)
	})
	try("setnil", func() { x := mk(); x = nil; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("setnilh", func() { x := net.ParseIP("1.2.3.4"); x = nil; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("mapany", func() { m := map[string]any{"k": B("a")}; x := m["k"]; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("mapok", func() {
		m := map[string]any{"k": B("a")}
		x, ok := m["k"]
		x = []byte("ab")
		fmt.Printf("%T %v\n", x, ok)
	})
	try("idxany", func() { m := []any{B("a")}; x := m[0]; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("chany", func() { c := make(chan any, 1); c <- B("a"); x := <-c; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("fldany", func() { s := struct{ F any }{B("a")}; x := s.F; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("derany", func() { var a any = B("a"); p := &a; x := *p; x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("two", func() { x, n := twoany(); x = []byte("ab"); fmt.Printf("%T %v\n", x, n) })
	try("clany", func() { f := func() any { return B("a") }; x := f(); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("methany", func() { x := S{}.A(); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("ifmany", func() { var i interface{ A() any } = S{}; x := i.A(); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("gen", func() { g1[any](B("a"), []byte("b")) })
	try("genret", func() { x := id[any](B("a")); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("genel", func() { x := first([]any{B("a")}); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("hostany", func() {
		ctx := context.WithValue(context.Background(), "k", B("a"))
		x := ctx.Value("k")
		x = []byte("ab")
		fmt.Printf("%T\n", x)
	})
	try("atomic", func() { var a atomic.Value; a.Store(net.IP{1}); x := a.Load(); x = []byte("ab"); fmt.Printf("%T\n", x) })
	try("rangeany", func() {
		for _, x := range []any{B("a")} {
			x = []byte("ab")
			fmt.Printf("%T\n", x)
		}
	})
	try("rangemap", func() {
		for _, x := range map[int]any{1: B("a")} {
			x = []byte("ab")
			fmt.Printf("%T\n", x)
		}
	})
	try("rangeseq", func() {
		for x := range slices.Values([]any{B("a")}) {
			x = []byte("ab")
			fmt.Printf("%T\n", x)
		}
	})
	try("rangef", func() {
		for x := range seq {
			x = []byte("ab")
			fmt.Printf("%T\n", x)
		}
	})
	try("other", func() { m := map[string]any{"k": B("a")}; x := m["k"]; x = C("ab"); fmt.Printf("%T\n", x) })
	try("map", func() { m := mkm(); m = map[string]int{"a": 1, "b": 2}; fmt.Println(m.Len()) })
	try("mapnil", func() { m := mkm(); m = nil; fmt.Println(m.Len()); m = map[string]int{"a": 1}; fmt.Println(m.Len()) })
	try("fn", func() { f := mkf(); f = func(i int) int { return i }; fmt.Println(f.Twice(2)) })
	try("fnd", func() { f := mkf(); f = plain; fmt.Println(f.Twice(2)) })
	try("ch", func() { c := mkc(); c = make(chan int, 3); fmt.Println(c.Cap()) })
	try("arr", func() { c := mka(); c = [2]int{1, 2}; fmt.Println(c.Sum()) })
	try("url", func() { q, _ := url.ParseQuery("a=1"); q = map[string][]string{"b": {"2"}}; fmt.Println(q.Get("b")) })
	try("urlv", func() { var q url.Values = map[string][]string{"b": {"2"}}; fmt.Println(q.Get("b")) })
	try("struct", func() { p := mkp(); p = struct{ X int }{3}; fmt.Println(p.Get()) })
	try("share", func() {
		b := mk()
		u := []byte("abc")
		b = u
		b[0] = 'z'
		fmt.Println(string(u), b.Hi())
		u = b
		fmt.Printf("%T\n", u)
	})
	try("sharei", func() { x := ints(); u := []int{3, 1, 2}; x = u; x.Sort(); fmt.Println(u) })
	try("alias", func() {
		b := mk()
		b = append([]byte(nil), 'a')
		fmt.Printf("%T\n", b)
		b = []byte("s")
		fmt.Printf("%T\n", b)
	})
	try("rev", func() { u := []byte("a"); u = mk(); fmt.Printf("%T\n", u) })
	try("revh", func() { u := []byte("a"); u = net.ParseIP("1.2.3.4"); fmt.Printf("%T\n", u) })
	try("multi", func() { a, b := mk(), mk(); a, b = []byte("1"), []byte("22"); fmt.Println(a.Hi(), b.Hi()) })
	try("ptr", func() { a := mk(); p := &a; *p = []byte("22"); fmt.Println(a.Hi(), p.Hi()) })
	try("typedsw", func() {
		var v any = mk()
		switch x := v.(type) {
		case B:
			x = []byte("22")
			fmt.Println(x.Hi())
		}
	})
	try("swany", func() {
		var v any = mk()
		switch x := v.(type) {
		case B, C:
			x = []byte("22")
			fmt.Printf("%T\n", x)
		}
	})
	try("nested", func() { x := mkn(); x = [][]int{{1}, {2}}; fmt.Println(x.Len()) })
	try("poolany", func() {
		p := sync.Pool{New: func() any { return B("a") }}
		x := p.Get()
		x = []byte("22")
		fmt.Printf("%T\n", x)
	})
	try("ganys", func() { gany = []byte("22"); fmt.Printf("%T\n", gany) })
	try("ganyi", func() { gidx = []byte("22"); fmt.Printf("%T\n", gidx) })
}

type C []byte
type M map[string]int

func (m M) Len() int { return len(m) }

type F func(int) int

func (f F) Twice(i int) int { return f(i) + f(i) }

type Ch chan int

func (c Ch) Cap() int { return cap(c) }

type A [2]int

func (a A) Sum() int { return a[0] + a[1] }

type P struct{ X int }

func (p P) Get() int { return p.X }

type N [][]int

func (n N) Len() int           { return len(n) }
func mkm() M                   { return M{} }
func mkf() F                   { return func(int) int { return 0 } }
func mkc() Ch                  { return make(Ch) }
func mka() A                   { return A{} }
func mkp() P                   { return P{} }
func mkn() N                   { return nil }
func plain(i int) int          { return i }
func twoany() (any, int)       { return B("x"), 1 }
func (s S) A() any             { return B("x") }
func g1[T any](v, w T)         { x := v; x = w; fmt.Printf("%T\n", x) }
func id[T any](v T) T          { return v }
func first[T any](v []T) T     { x := v[0]; return x }
func seq(yield func(any) bool) { yield(B("a")) }

var gany = anyv()
var gmap = map[string]any{"k": B("a")}
var gidx = gmap["k"]
