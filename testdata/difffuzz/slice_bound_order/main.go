package main

import "fmt"

type l struct {
	o int
	s string
	b []int
}

func (l *l) scan() int { l.o += 3; return l.o }
func (l *l) nop() int  { return 5 }
func f() int           { g += 2; return g }

var g = 1

func main() {
	x := &l{1, "abcdefgh", []int{0, 1, 2, 3, 4, 5, 6, 7}}
	t := x.s[x.o-1 : x.scan()]
	fmt.Printf("%q\n", t)
	x.o = 1
	fmt.Printf("%q\n", x.s[x.o:x.scan()])
	x.o = 1
	fmt.Println(x.b[x.o-1:x.scan()], x.o)
	x.o = 1
	fmt.Println(x.b[x.o:x.scan()], x.o)
	x.o = 1
	fmt.Println(x.b[x.o-1:x.scan():x.o+1], x.o)
	fmt.Printf("%q\n", x.s[g:f()])
	g = 1
	fmt.Printf("%q\n", x.s[g-1:f()])
	i := 1
	h := func() int { i += 2; return i }
	fmt.Printf("%q\n", x.s[i:h()])
	i = 1
	fmt.Printf("%q\n", x.s[i-1:h()])
	i = 1
	fmt.Println(x.b[i+0 : h()])
	k := 1
	fmt.Printf("%q\n", x.s[k:x.nop()])
	i = 1
	fmt.Println(i-1, h(), i, x.b[i]+h()*0)
	i = 1
	fmt.Println(x.b[i]+h(), i+h(), i-1+h())
	q := []int{1, 2, 3}
	cut := func() int { q = q[:1]; return 4 }
	fmt.Println(x.b[len(q):cut()])
	q = []int{1, 2}
	fmt.Println(x.b[len(q)-1 : cut()])
	y := &x
	other := func() int { *y = &l{0, "ABCDEFGH", []int{9, 9, 9, 9, 9, 9, 9}}; return 3 }
	x.o = 1
	fmt.Println(x.b[x.o:other()], x.o)
	x = &l{1, "abcdefgh", []int{0, 1, 2, 3, 4, 5, 6, 7}}
	get := func() []int { x.o = 2; fmt.Print("get "); return x.b }
	fmt.Println(get()[x.o+0 : x.scan()])
	x.o = 0
	arr := [5]int{1, 2, 3, 4, 5}
	fmt.Println(arr[x.o:x.scan()], arr[int(x.o)-1:x.nop()])
	var np *l
	func() { defer func() { fmt.Println(recover(), x.o) }(); x.o = 1; _ = x.b[np.o:x.scan()] }()
	func() { defer func() { fmt.Println(recover(), x.o) }(); x.o = 1; _ = x.b[q[9]:x.scan()] }()
	m := map[string]int{"a": 1}
	sm := func() int { m["a"] = 2; return 5 }
	fmt.Println(x.b[m["a"]:sm()], x.s[m["a"]-1:x.nop()])
}
