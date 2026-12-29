package main

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"
	"text/template"
)

type item[T any] struct {
	v any
	t T
}
type C[T any] struct {
	m  map[string]T
	ch chan T
	s  []T
	it *item[T]
	f  func() T
}

func (c *C[T]) Get(k string) (T, bool) { v, ok := c.m[k]; return v, ok }
func (c *C[T]) Map() map[string]T      { return c.m }
func (c *C[T]) Ch() chan T             { return c.ch }
func (c *C[T]) S() []T                 { return c.s }
func (c *C[T]) It() *item[T]           { return c.it }
func (c *C[T]) F() func() T            { return c.f }
func (c *C[T]) P() *T                  { return &c.s[0] }

func inner[T any](c *C[T], z T) {
	x := c.s[0]
	x = z
	fmt.Printf("in %T", x)
	y := c.Map()["a"]
	y = z
	fmt.Printf(" %T", y)
	w := c.It().t
	w = z
	fmt.Printf(" %T\n", w)
}

type pq []any

func (p pq) Len() int           { return len(p) }
func (p pq) Less(i, j int) bool { return fmt.Sprint(p[i]) < fmt.Sprint(p[j]) }
func (p pq) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
func (p *pq) Push(v any)        { *p = append(*p, v) }
func (p *pq) Pop() any          { o := *p; v := o[len(o)-1]; *p = o[:len(o)-1]; return v }

type E1 struct{}

func (E1) Error() string { return "e1" }

func main() {
	f := 3.5
	c := &C[any]{m: map[string]any{"a": 1}, ch: make(chan any, 3), s: []any{1}, it: &item[any]{1, 1}, f: func() any { return 1 }}
	c.ch <- 1
	c.ch <- 1
	{
		y, _ := c.Get("a")
		y = f
		fmt.Printf("1 %T\n", y)
	}
	{
		y := c.Map()["a"]
		y = f
		fmt.Printf("2 %T\n", y)
	}
	{
		y := <-c.Ch()
		y = f
		fmt.Printf("3 %T\n", y)
	}
	{
		y := c.S()[0]
		y = f
		fmt.Printf("4 %T\n", y)
	}
	{
		y := c.It().v
		y = f
		fmt.Printf("5 %T\n", y)
	}
	{
		y := c.It().t
		y = f
		fmt.Printf("6 %T\n", y)
	}
	{
		y := c.F()()
		y = f
		fmt.Printf("7 %T\n", y)
	}
	{
		y := *c.P()
		y = f
		fmt.Printf("8 %T\n", y)
	}
	{
		y, ok := <-c.Ch()
		y = f
		fmt.Printf("9 %T %v\n", y, ok)
	}
	{
		y, ok := c.Map()["a"]
		y = f
		fmt.Printf("10 %T %v\n", y, ok)
	}
	{
		for _, y := range c.S() {
			y = f
			fmt.Printf("11 %T\n", y)
		}
	}
	{
		for k, y := range c.Map() {
			y = f
			fmt.Printf("12 %T %v\n", y, k)
		}
	}
	inner(c, any(f))
	{
		h := &pq{1, 2}
		y := heap.Pop(h)
		y = f
		fmt.Printf("13 %T\n", y)
	}
	{
		var m sync.Map
		m.Store(1, 1)
		y, _ := m.Load(1)
		y = f
		fmt.Printf("14 %T\n", y)
	}
	{
		p := sync.Pool{New: func() any { return 1 }}
		y := p.Get()
		y = f
		fmt.Printf("15 %T\n", y)
	}
	{
		y := reflect.ValueOf(1).Interface()
		y = f
		fmt.Printf("16 %T\n", y)
	}
	{
		y := context.WithValue(context.Background(), "a", 1).Value("a")
		y = f
		fmt.Printf("17 %T\n", y)
	}
	{
		m := template.FuncMap{"a": 1}
		y := m["a"]
		y = f
		fmt.Printf("18 %T\n", y)
	}
	{
		err := errors.Join(E1{})
		err = E1{}
		err = io.EOF
		fmt.Println("19", err)
	}
	{
		_, err := os.Open("/nonexist")
		err = E1{}
		err = io.EOF
		fmt.Println("20", err)
	}
	{
		e := fmt.Errorf("x %w", E1{})
		y := errors.Unwrap(e)
		y = io.EOF
		fmt.Println("21", y)
	}
	{
		s := struct{ a any }{1}
		y := s.a
		y = f
		fmt.Printf("22 %T\n", y)
	}
	{
		a, b := c.S()[0], c.It().v
		a, b = f, "s"
		fmt.Printf("23 %T %T\n", a, b)
	}
}
