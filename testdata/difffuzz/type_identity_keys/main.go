package main

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"net"
	"reflect"
	"sort"
	"time"
)

type Dur = time.Duration
type Pair[A, B any] struct {
	X A
	Y B
}
type Flip[A, B any] = Pair[B, A]
type G[T any] struct{ V T }

// eq reports whether a and b, equal but for their types, share a map key,
// compare equal, have one reflect.Type and are deeply equal.
func eq(a, b any) string {
	m := map[any]int{}
	m[a]++
	m[b]++
	return fmt.Sprint(len(m), a == b, reflect.TypeOf(a) == reflect.TypeOf(b), reflect.DeepEqual(a, b))
}

func local1() any { type L struct{ X int }; return [1]L{} }
func local2() any { type L struct{ X int }; return [1]L{} }
func localg[T any]() any {
	type L struct{ X T }
	return [1]*L{}
}

type badReader struct{}

func (badReader) Read() string { return "" }

type badCtx struct{}

func (badCtx) Deadline() (int, bool) { return 0, false }
func (badCtx) Done() <-chan struct{} { return nil }
func (badCtx) Err() error            { return nil }
func (badCtx) Value(any) any         { return nil }

type goodCtx struct{ badCtx }

func (goodCtx) Deadline() (time.Time, bool) { return time.Time{}, false }

type addr struct{}

func (addr) Network() string { return "n" }
func (addr) String() string  { return "s" }

type lis struct{}

func (lis) Accept() (net.Conn, error) { return nil, nil }
func (lis) Close() error              { return nil }
func (lis) Addr() net.Addr            { return addr{} }

type model struct{}

func (model) Convert(c color.Color) color.Color { return c }

type sorter struct{}

func (sorter) Len() int           { return 0 }
func (sorter) Less(i, j int) bool { return false }
func (sorter) Swap(i, j int)      {}

type badSorter struct{ sorter }

func (badSorter) Swap(i int) {}

func main() {
	fmt.Println("dur", eq([1]Dur{}, [1]time.Duration{}))
	fmt.Println("dirs", eq((chan int)(nil), (<-chan int)(nil)), eq((chan<- int)(nil), (<-chan int)(nil)))
	fmt.Println("nested dirs", eq((chan (<-chan int))(nil), (chan<- (chan int))(nil)))
	fmt.Println("ptr", eq((*func())(nil), (*func(int))(nil)), eq((*func(x int))(nil), (*func(int))(nil)))
	fmt.Println("generic alias", eq(Flip[int, string]{}, Pair[string, int]{}), eq([1]Flip[int, string]{}, [1]Pair[string, int]{}), eq([1]Flip[int, string]{}, [1]Pair[int, string]{}))
	fmt.Println("local", eq(local1(), local2()), eq(local1(), local1()))
	fmt.Println("localg", len(map[any]int{localg[int](): 1, localg[string](): 2}), reflect.TypeOf(localg[int]()) == reflect.TypeOf(localg[string]()))
	fmt.Println("len", eq([0x10]int{}, [16]int{}), eq([2]int{}, [3]int{}))
	fmt.Println("tags", eq(struct {
		X int `a:"b"`
	}{}, struct{ X int }{}))
	fmt.Println("byte", eq([1]byte{}, [1]uint8{}), eq(G[rune]{}, G[int32]{}))
	fmt.Println("host arr", eq([1]color.RGBA{}, [1]color.RGBA{}), eq([1]color.RGBA{}, [1]color.NRGBA{}))
	fmt.Println("ctx", eq(G[*interface{ context.Context }]{}, G[*interface {
		Deadline() (time.Time, bool)
		Done() <-chan struct{}
		Err() error
		Value(key interface{}) any
	}]{}))
	fmt.Println("model", eq(G[*interface{ color.Model }]{}, G[*interface{ Convert(color.Color) color.Color }]{}))
	fmt.Println("lis", eq(G[*interface{ net.Listener }]{}, G[*interface {
		Accept() (net.Conn, error)
		io.Closer
		Addr() net.Addr
	}]{}))
	var vs = []any{badReader{}, badCtx{}, goodCtx{}, addr{}, lis{}, model{}, sorter{}, badSorter{}}
	for _, v := range vs {
		_, a := v.(io.Reader)
		_, b := v.(context.Context)
		_, c := v.(net.Addr)
		_, d := v.(net.Listener)
		_, e := v.(color.Model)
		_, f := v.(sort.Interface)
		_, g := v.(fmt.Stringer)
		fmt.Printf("%T %v %v %v %v %v %v %v\n", v, a, b, c, d, e, f, g)
	}
	func() {
		defer func() { fmt.Println(recover()) }()
		_ = vs[0].(io.Reader)
	}()
	func() {
		defer func() { fmt.Println(recover()) }()
		_ = vs[1].(context.Context)
	}()
	t := reflect.TypeFor[io.Reader]()
	fmt.Println(t.NumMethod(), t.Method(0).Name, t.Method(0).Type)
	ct := reflect.TypeFor[context.Context]()
	for i := range ct.NumMethod() {
		fmt.Println(ct.Method(i).Name, ct.Method(i).Type)
	}
	fmt.Println(reflect.TypeOf(badReader{}).Implements(t), reflect.TypeOf(goodCtx{}).Implements(ct), reflect.TypeOf(badCtx{}).Implements(ct))
}
