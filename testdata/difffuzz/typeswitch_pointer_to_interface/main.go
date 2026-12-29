// A pointer to an interface variable matches only the pointer to that
// interface type in a type switch or an assertion, whatever the variable holds.
package main

import "fmt"

type B []byte

func kind(v any) string {
	switch p := v.(type) {
	case *string:
		return "*string " + *p
	case *int:
		return "*int"
	case *uint64:
		return "*uint64"
	case *[]byte:
		return "*[]byte"
	case *map[string]int:
		return "*map"
	case *error:
		return "*error"
	case *any:
		return "*any"
	}
	return "other"
}

type S struct{ F any }

func main() {
	for _, x := range []any{"", 1, uint64(2), []byte{1}, map[string]int{}, nil, fmt.Errorf("x")} {
		var y any = x
		_, a := any(&y).(*string)
		_, b := any(&y).(*any)
		s := S{x}
		l := []any{x}
		m := new(any)
		*m = x
		fmt.Println(kind(&y), kind(&s.F), kind(&l[0]), kind(m), a, b)
		fmt.Printf("%T %T %T %T\n", &y, &s.F, &l[0], m)
	}
	var e error = fmt.Errorf("q")
	fmt.Println(kind(&e))
	b := B{1}
	fmt.Println(kind(&b))
}

type E error
type A = any
type R interface{ Read([]byte) (int, error) }

func Scan(dst any, v any) string {
	switch d := dst.(type) {
	case *string:
		*d = "s"
	case *interface{}:
		*d = v
		return "iface"
	case *R:
		return "R"
	case *fmt.Stringer:
		return "stringer"
	case *E:
		return "E"
	case **string:
		return "**string"
	case **any:
		return "**any"
	default:
		return fmt.Sprintf("? %T", dst)
	}
	return "string"
}

type gen[T any] struct{ v T }

func isPtr[T any](v any) bool { _, ok := v.(*T); return ok }

func init() {
	var a A = "x"
	var r R
	var st fmt.Stringer
	var e E = fmt.Errorf("z")
	s := "q"
	ps := &s
	pa := &a
	fmt.Println(Scan(&a, 3), a, Scan(&r, 1), Scan(&st, 1), Scan(&e, 1), Scan(&s, 1), Scan(&ps, 1), Scan(&pa, 1), Scan(&*pa, 2))
	g := gen[any]{"x"}
	h := gen[string]{"x"}
	fmt.Println(Scan(&g.v, 1), Scan(&h.v, 1), isPtr[any](&g.v), isPtr[string](&g.v), isPtr[any](&h.v), isPtr[string](&h.v), isPtr[any](&a), isPtr[string](&a))
	arr := [2]any{"a", nil}
	ss := []string{"b"}
	fmt.Println(Scan(&arr[0], 1), Scan(&arr[1], 1), Scan(&ss[0], 1), isPtr[any](&ss[0]))
	func(xs ...any) {
		for i := range xs {
			fmt.Print(Scan(&xs[i], i), " ")
		}
		fmt.Println(xs)
	}("a", 1, nil)
	vals := make([]any, 2)
	ptrs := make([]any, 2)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	fmt.Println(Scan(ptrs[0], "p"), Scan(ptrs[1], 7), vals)
}

func anyf() any         { return "f" }
func two() (any, error) { return 1, nil }
func id[T any](v T) T   { return v }

func init() {
	x := anyf()
	y, err := two()
	m := map[string]any{"a": 1}
	z := m["a"]
	w, ok := m["a"]
	fmt.Println(Scan(&x, 1), Scan(&y, 1), isPtr[error](&err), Scan(&z, 1), Scan(&w, 1), isPtr[bool](&ok))
	for _, v := range []any{1, "a"} {
		fmt.Print(Scan(&v, 1), " ")
	}
	for k, v := range m {
		fmt.Print(Scan(&v, 1), isPtr[string](&k), " ")
	}
	ch := make(chan any, 1)
	ch <- "q"
	c := <-ch
	ch <- "q"
	d, _ := <-ch
	t := any("t")
	u := id(t)
	n := new(any)
	k := new(string)
	fmt.Println(Scan(&c, 1), Scan(&d, 1), Scan(&t, 1), Scan(&u, 1), Scan(n, 1), Scan(k, 1), Scan(&k, 1), Scan(&n, 1))
	f := func() (r any) { defer func() { r = Scan(&r, 1) }(); return "a" }
	fmt.Println(f())
	q := x
	st, _ := t.(any)
	l := []any{1}
	e := l[0]
	S := S{F: 1}
	sf := S.F
	fmt.Println(Scan(&q, 1), Scan(&st, 1), Scan(&e, 1), Scan(&sf, 1), Scan(&S, 1))
	switch v := x.(type) {
	case string, int:
		fmt.Println(Scan(&v, 1))
	case nil:
	}
	switch v := t.(type) {
	case string:
		fmt.Println(Scan(&v, 1))
	}
}

type hold struct {
	E error
	F any
}

func init() {
	h := hold{F: 3, E: fmt.Errorf("e")}
	switch v := h.F.(type) {
	case string, int:
		p := &v
		*p = "changed"
		v = 2.5
		fmt.Printf("%T %v\n", p, v)
	}
	switch v := any(h.E).(type) {
	case fmt.Stringer:
	case error:
		p := &v
		fmt.Printf("%T %v\n", p, isPtr[error](p))
	}
	switch v := h.E.(type) {
	case nil:
	default:
		p := &v
		fmt.Printf("%T %v %v\n", p, isPtr[error](p), isPtr[any](p))
	}
	switch v := anyf().(type) {
	case nil:
		_ = &v
	default:
		fmt.Printf("%T\n", &v)
		func() { v = 1 }()
		fmt.Println(v)
	}
}
