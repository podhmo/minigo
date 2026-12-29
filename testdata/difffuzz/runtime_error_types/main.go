package main

import (
	"errors"
	"fmt"
	"net"
	"runtime"
)

func f(k int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *runtime.TypeAssertionError:
				err = e
				fmt.Printf("%T TA\n", e)
			case *runtime.PanicNilError:
				err = e
				fmt.Printf("%T NIL\n", e)
			case runtime.Error:
				err = e
				fmt.Println("RT")
			default:
				err = fmt.Errorf("%v", e)
			}
		}
	}()
	var x any = 1
	switch k {
	case 0:
		_ = x.(string)
	case 1:
		panic(nil)
	case 2:
		var m map[string]int
		m["a"] = 1
	case 3:
		_ = x.(fmt.Stringer)
	case 4:
		panic("p")
	}
	return nil
}
func main() {
	for i := range 5 {
		fmt.Println(f(i))
	}
	var e error = net.UnknownNetworkError("q")
	var u net.UnknownNetworkError
	fmt.Println(errors.As(e, &u), u, string(u), len(u))
	_, err := net.Dial("foo", "x")
	fmt.Println(err, errors.As(err, &u), u)
	fmt.Println(net.InvalidAddrError("z"), u == "foo")
	_, err = net.ResolveTCPAddr("zz", "a:1")
	fmt.Println(err, errors.As(err, &u))
}
