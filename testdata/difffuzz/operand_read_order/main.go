package main

import "fmt"

type N struct {
	v  int
	s  []int
	fn func(int) int
}

func (n N) val(k int) int  { return n.v*100 + k }
func (n *N) ptr(k int) int { return n.v*100 + k }

type I interface{ val(int) int }

var g []int

func main() {
	s := []int{1, 2, 3}
	grow := func() int { s = []int{7, 8, 9}; return 1 }
	fmt.Println(s[grow()])
	s = []int{1, 2, 3}
	x := s[grow()]
	fmt.Println(x)
	s = []int{1, 2, 3}
	y := s[grow():]
	fmt.Println(y)
	s = []int{1, 2, 3}
	fmt.Println(s[0:grow()], len(s))
	m := map[int]int{1: 1}
	mg := func() int { m = map[int]int{1: 5}; return 1 }
	fmt.Println(m[mg()])
	m = map[int]int{1: 1}
	v, ok := m[mg()]
	fmt.Println(v, ok)
	n := N{v: 1}
	set := func() int { n = N{v: 2}; return 3 }
	fmt.Println(n.val(set()))
	n = N{v: 1}
	fmt.Println(n.ptr(set()))
	n = N{v: 1}
	p := &n
	setp := func() int { p = &N{v: 4}; return 3 }
	fmt.Println(p.val(setp()))
	p = &n
	fmt.Println(p.ptr(setp()))
	n = N{v: 1}
	var i I = n
	seti := func() int { i = N{v: 9}; return 3 }
	fmt.Println(i.val(seti()))
	f := func(k int) int { return k }
	setf := func() int { f = func(k int) int { return -k }; return 3 }
	fmt.Println(f(setf()))
	n = N{fn: func(k int) int { return k }}
	setfn := func() int { n.fn = func(k int) int { return -k }; return 3 }
	fmt.Println(n.fn(setfn()))
	s = []int{1, 2, 3}
	if s[grow()] == 8 {
		fmt.Println("late")
	}
	a := [3]int{1, 2, 3}
	seta := func() int { a[1] = 50; return 1 }
	fmt.Println(a[seta()])
	pa := &a
	setpa := func() int { pa = &[3]int{4, 5, 6}; return 1 }
	fmt.Println(pa[setpa()])
	ch := make(chan int, 1)
	old := ch
	setc := func() int { ch = make(chan int, 1); return 1 }
	ch <- setc()
	fmt.Println(len(old), len(ch))
	k := 1
	inc := func() int { k++; return k }
	s = []int{1, 2, 3, 4}
	s[inc()]++
	fmt.Println(s)
	s = []int{1, 2, 3, 4}
	s[grow()]++
	fmt.Println(s)
	s = []int{1, 2, 3}
	s = append(s, grow())
	fmt.Println(s)
	s = []int{1, 2, 3}
	fmt.Println(copy(s, []int{grow()}), s)
	str := "abc"
	sets := func() int { str = "xyz"; return 1 }
	fmt.Println(str[sets()], str)
	str = "abc"
	fmt.Println(str + fmt.Sprint(sets()))
	for idx, e := range []int{k, inc(), k} {
		fmt.Print(idx, e, " ")
	}
	fmt.Println()
	switch k {
	case inc():
		fmt.Println("same")
	default:
		fmt.Println("other")
	}
	var e any = s
	sete := func() int { e = []int{100, 200}; return 1 }
	fmt.Println(e.([]int)[sete()])
	k = 1
	s = []int{1, 2, 3, 4}
	delete(m, func() int { m = map[int]int{1: 1}; return 1 }())
	fmt.Println(m)
}
