// A := keeps the result type of each call on its right-hand side, generic
// ones included, and does not retype a variable it only assigns to.
package main

import (
	"fmt"
	"net"
	"sync/atomic"
)

type B []byte

func (b B) Hi() string         { return "hi" + string(b) }
func id[T any](v T) T          { return v }
func pair[T any](v T) (T, any) { return v, v }
func try(n string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	f()
}

var gip, gx = net.ParseIP("1.2.3.4"), id[any](B("g"))

func main() {
	gip = []byte{1, 2, 3, 4}
	gx = []byte("h")
	fmt.Printf("%v %T\n", gip.String(), gx)
	var a atomic.Value
	a.Store(net.IP{1})
	try("1", func() {
		ip, x := net.ParseIP("1.2.3.4"), a.Load()
		ip = []byte{4, 3, 2, 1}
		fmt.Println(ip.String())
		x = []byte{1}
		fmt.Printf("%T\n", x)
	})
	try("2", func() {
		x, ip := a.Load(), net.ParseIP("1.2.3.4")
		x = []byte{1}
		ip = []byte{4, 3, 2, 1}
		fmt.Printf("%T %v\n", x, ip.String())
	})
	try("3", func() {
		x := a.Load()
		x, ok := net.ParseIP("1.2.3.4"), true
		x = []byte{1}
		fmt.Printf("%T %v\n", x, ok)
	})
	try("4", func() {
		x := id(B("a"))
		x = []byte("b")
		fmt.Println(x.Hi())
	})
	try("5", func() {
		x := id[any](B("a"))
		x = []byte("b")
		fmt.Printf("%T\n", x)
	})
	try("6", func() {
		x, y := pair(B("a"))
		x = []byte("b")
		y = []byte("c")
		fmt.Printf("%v %T\n", x.Hi(), y)
	})
	try("7", func() {
		x, z := id(B("a")), id(any(B("q")))
		x = []byte("b")
		z = []byte("c")
		fmt.Printf("%v %T\n", x.Hi(), z)
	})
	try("8", func() {
		var x any = 1
		x, ok := id(B("a")), true
		x = []byte("c")
		fmt.Printf("%T %v\n", x, ok)
	})
}
