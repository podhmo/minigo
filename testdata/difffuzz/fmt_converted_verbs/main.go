package main

import (
	"fmt"
	"strings"
)

type S struct {
	A int
	B *S
}

func (s *S) String() string {
	type plain S
	return fmt.Sprintf("<%v %+v %#v %T>", (*plain)(s), plain(*s), plain(*s), (*plain)(s))
}

type L []int

func (l *L) String() string {
	type plain L
	return fmt.Sprintf("L%v %v %s", (*plain)(l), plain(*l), fmt.Sprintf("%#v", (*plain)(l)))
}

type M map[string]int

func (m M) String() string {
	type plain M
	return fmt.Sprintf("M%v %v", (*plain)(&m), plain(m))
}

type G struct{ S strings.Builder }

type E struct {
	fmt.Stringer
	N int
}

func (e *E) Format(f fmt.State, verb rune) {
	type plain E
	fmt.Fprintf(f, "%d", (*plain)(e).N)
}

type N int

func (n N) String() string {
	type plain N
	return fmt.Sprintf("N%d %v %v", n, plain(n), *(*plain)(&n))
}

type P *S

func main() {
	fmt.Println(&S{A: 1})
	fmt.Printf("%v %s\n", &S{A: 2}, &S{A: 2})
	l := L{1, 2}
	fmt.Println(&l, l)
	fmt.Println(M{"a": 1})
	fmt.Println(&E{N: 4})
	fmt.Println(N(3))
	fmt.Println(fmt.Sprint(P(&S{A: 5})))
	type plain S
	x := &S{A: 6}
	a := fmt.Sprint([]*plain{(*plain)(x)})
	b := fmt.Sprintf("[%p]", x)
	fmt.Println(a == b)
	fmt.Printf("%#v\n", (*plain)(x))
	fmt.Println(fmt.Sprintf("%p", (*plain)(x)) == fmt.Sprintf("%p", x))
}
