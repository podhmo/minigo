package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

type N int

func (n *N) I()    { *n++ }
func (n N) V() int { return int(n) * 10 }

type B []byte

func (b *B) C() { *b = (*b)[1:] }

type in struct {
	n N
	b B
}
type it struct {
	in
	n2 N
	x  in
	p  *in
	ns []N
	mm map[string]N
	h  http.Header
	mu sync.Mutex
	sb strings.Builder
	q  [2]N
}

func mk() *it {
	return &it{in: in{b: B{1, 2, 3}}, p: &in{b: B{4, 5}}, ns: make([]N, 2), h: http.Header{}}
}

var g = mk()

func get() *it { return g }
func getv() it { return it{n2: 3, ns: g.ns} }
func sl() []it { return S }
func ns() []N  { return g.ns }

var S = make([]it, 2)
var GM = map[string]in{"a": {n: 5}}
var PM = map[string]*it{"a": g}

func main() {
	get().n2.I()
	get().x.n.I()
	get().p.b.C()
	get().n.I()
	get().ns[1].I()
	get().q[1].I()
	fmt.Println(g.n2, g.x.n, g.p.b, g.in.n, g.ns, g.q)
	sl()[1].n2.I()
	sl()[1].x.n.I()
	sl()[1].q[0].I()
	ns()[0].I()
	fmt.Println(S[1].n2, S[1].x.n, S[1].q, g.ns)
	fmt.Println(getv().n2.V(), GM["a"].n.V(), GM["z"].n.V(), sl()[0].n2.V(), ns()[0].V())
	PM["a"].n2.I()
	PM["a"].p.n.I()
	PM["a"].ns[0].I()
	PM["a"].sb.WriteString("hi")
	PM["a"].sb.WriteString("!")
	fmt.Println(g.n2, g.p.n, g.ns, g.sb.String(), PM["a"].sb.Len())
	get().h.Set("a", "b")
	PM["a"].h.Add("a", "c")
	fmt.Println(g.h, get().h.Get("a"))
	get().mu.Lock()
	fmt.Println(PM["a"].mu.TryLock())
	PM["a"].mu.Unlock()
	S[0].mu.Lock()
	fmt.Println(S[0].mu.TryLock())
	var a any = g
	a.(*it).n2.I()
	(&S[0]).n2.I()
	(*g).n2.I()
	(*get()).n2.I()
	c := make(chan *it, 1)
	c <- g
	(<-c).n2.I()
	fmt.Println(g.n2, S[0].n2)
	f := get().n2.I
	f()
	f()
	h := S[0].n2.I
	h()
	k := PM["a"].p.n.I
	k()
	fmt.Println(g.n2, S[0].n2, g.p.n)
	defer func() {
		fmt.Println(g.n2, recover())
		func() { defer func() { fmt.Println(recover()) }(); PM["none"].n2.I() }()
		func() { defer func() { fmt.Println(recover()) }(); S[5].n2.I() }()
	}()
	defer get().n2.I()
	func() { defer S[0].n2.I() }()
	fmt.Println(S[0].n2)
	u, _ := url.Parse("http://h/p?a=1")
	us := []*url.URL{u}
	fmt.Println(us[0].Query().Get("a"), us[0].User.Username())
	rs := []*http.Request{{Header: http.Header{"X": {"y"}}, URL: u}}
	rs[0].Header.Set("Z", "1")
	fmt.Println(rs[0].Header.Get("X"), rs[0].URL.Query().Get("a"), len(rs[0].Header), rs[0].URL.Path)
	var nilp *it
	nilp.n2.I()
}
