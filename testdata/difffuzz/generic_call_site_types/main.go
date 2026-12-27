// One call site of a generic function sees arguments of changing types, and
// the types its body spells depend on the instance.
package main

import (
	"fmt"
	"sync"
)

type num interface {
	~int | ~int32 | ~uint8 | ~string
}

type (
	myInt int
	bytes []byte
	node  interface{ id() int }
	leaf  struct{ n int }
)

func (l *leaf) id() int { return l.n }

func name[T any](x T) string { return fmt.Sprintf("%T", x) }

func ptr[T any](p *T, xs ...T) string {
	var zero T
	return fmt.Sprintf("%T %T %T %v", p, xs, []T{zero}, len(xs))
}

func elems[S ~[]E, E any](s S) string {
	type box struct{ e E }
	var m map[string]E
	b := box{}
	return fmt.Sprintf("%T %T %T %T", s, b.e, m, []*E{})
}

func local[T num](x T) string {
	type L struct{ v T }
	var a any = L{x}
	_, same := a.(L)
	f := func(y T) []L { return []L{{y}} }
	return fmt.Sprintf("%v %v %v", same, a, f(x))
}

func at[I ~int | ~int32](b []byte, i I) byte {
	b = b[i : i+2]
	return b[1]
}

func wrap[T any](x T) any { return []T{x} }

func outer[T any](xs []T) string {
	r := ""
	for _, x := range xs {
		r += name(x) + name([]T{x}) + name(&x) + " "
	}
	return r
}

func main() {
	x, y, s := 1, myInt(2), "s"
	for _, v := range []any{&x, &y, &s, x, y, s, []int{}, []node{&leaf{1}}, []node{nil}, []*leaf{}, nil} {
		fmt.Print(name(v), " ")
	}
	fmt.Println()

	for i := 0; i < 3; i++ {
		fmt.Println(ptr(&x), ptr(&y, 1, 2), ptr(&s, "a"), ptr(new([]byte)))
		fmt.Println(elems([]int{1}), elems(bytes("ab")), elems([]node{&leaf{1}}), elems([][]string{nil}))
		fmt.Println(name(int32(3)), name(myInt(3)), name(3), name('c'), name(2.5), name(uint8(3)))
		fmt.Println(local(i), local(myInt(i)), local(fmt.Sprint(i)), local(byte(i)))
	}
	b := []byte("abcdef")
	sum := 0
	for i := range 4 {
		sum += int(at(b, i)) + int(at(b[1:], int32(3))) + int(at(b, int32(i)))
	}
	fmt.Println(sum)

	_, isInts := wrap(1).([]int)
	_, isMine := wrap(myInt(1)).([]int)
	fmt.Println(isInts, isMine, wrap(1), wrap("x"))
	fmt.Println(outer([]int{1, 2}), outer([]node{&leaf{1}}), outer([]myInt{1}), outer([]bytes{nil}))

	var wg sync.WaitGroup
	out := make([]string, 8)
	for g := range out {
		wg.Go(func() {
			for range 50 {
				if g%2 == 0 {
					out[g] = elems([]int{g}) + local(g)
				} else {
					out[g] = elems([]string{"g"}) + local("g")
				}
			}
		})
	}
	wg.Wait()
	fmt.Println(out)
}
