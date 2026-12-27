package main

import "fmt"

type item struct{ v any }
type in struct{}

func (c *in) V(v any) any                   { return v }
func (c *in) V2(v any) (any, error)         { return v, nil }
func (c *in) It(v any) *item                { return &item{v} }
func (c *in) Its(v any) []item              { return []item{{v}} }
func (c *in) As(v any) []any                { return []any{v} }
func (c *in) M(v any) map[string]any        { return map[string]any{"a": v} }
func (c *in) C(v any) chan any              { ch := make(chan any, 1); ch <- v; return ch }
func (c *in) S(v fmt.Stringer) fmt.Stringer { return v }

type I interface {
	V(v any) any
	V2(v any) (any, error)
	It(v any) *item
	Its(v any) []item
	As(v any) []any
	M(v any) map[string]any
	C(v any) chan any
	S(v fmt.Stringer) fmt.Stringer
}
type Out struct{ *in }

type A int

func (A) String() string { return "A" }

type B int

func (B) String() string { return "B" }

func id[T any](v T) T { return v }

var g = get().V(1)
var g2, g3 = get().V2(1)

func get() I { return &in{} }

func main() {
	i := get()
	var f float64 = 3
	{
		y := i.V(1)
		y = f
		fmt.Printf("1 %T\n", y)
		y = 3.0
		fmt.Printf("1 %T\n", y)
	}
	{
		y, _ := i.V2(1)
		y = f
		fmt.Printf("2 %T\n", y)
	}
	{
		y := i.It(1).v
		y = f
		fmt.Printf("3 %T\n", y)
	}
	{
		y := i.Its(1)[0].v
		y = f
		fmt.Printf("4 %T\n", y)
	}
	{
		y := i.As(1)[0]
		y = f
		fmt.Printf("5 %T\n", y)
	}
	{
		y := i.M(1)["a"]
		y = f
		fmt.Printf("6 %T\n", y)
	}
	{
		y, _ := i.M(1)["a"]
		y = f
		fmt.Printf("7 %T\n", y)
	}
	{
		y := <-i.C(1)
		y = f
		fmt.Printf("8 %T\n", y)
	}
	{
		y := i.S(A(1))
		y = B(2)
		fmt.Printf("9 %T\n", y)
	}
	{
		for _, y := range i.As(1) {
			y = f
			fmt.Printf("10 %T\n", y)
		}
	}
	{
		for _, y := range i.M(1) {
			y = f
			fmt.Printf("11 %T\n", y)
		}
	}
	{
		x := i.It(1)
		y := x.v
		y = f
		fmt.Printf("12 %T\n", y)
	}
	{
		x := i.Its(1)
		y := x[0]
		y.v = f
		z := x[0].v
		z = f
		fmt.Printf("13 %T %T\n", y.v, z)
	}
	{
		o := Out{&in{}}
		y := o.V(1)
		y = f
		fmt.Printf("14 %T\n", y)
	}
	{
		y := id(i.V(1))
		y = f
		fmt.Printf("15 %T\n", y)
	}
	{
		y := id[any](1)
		y = f
		fmt.Printf("16 %T\n", y)
	}
	{
		h := i.V
		y := h(1)
		y = f
		fmt.Printf("17 %T\n", y)
	}
	{
		y := func() any { return 1 }()
		y = f
		fmt.Printf("18 %T\n", y)
	}
	{
		y := i.V(1)
		func() { y = f }()
		fmt.Printf("19 %T\n", y)
	}
	{
		y := i.V(1)
		p := &y
		*p = f
		fmt.Printf("20 %T %T\n", y, p)
	}
	g = f
	g2 = f
	fmt.Printf("21 %T %T\n", g, g2)
	{
		y := i.V(1)
		if y == 1.0 {
			fmt.Println("bad")
		}
		y = nil
		fmt.Println("22", y)
	}
	{
		y := i.V(1)
		y = "s"
		fmt.Printf("23 %T\n", y)
	}
	{
		y := i.V(1)
		y = A(1)
		fmt.Printf("24 %T\n", y)
		y = 2
		fmt.Printf("24 %T\n", y)
	}
	{
		y := i.V(A(1))
		y = 2
		fmt.Printf("25 %T\n", y)
	}
	{
		y := i.V([]int{1})
		y = 2
		fmt.Printf("26 %T\n", y)
	}
	{
		y := i.It(A(1)).v
		y = 2
		fmt.Printf("27 %T\n", y)
	}
}
