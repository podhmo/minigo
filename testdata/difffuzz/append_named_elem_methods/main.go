package main

import (
	"fmt"
	"net"
	"reflect"
)

type B []byte

func (b B) N() int { return len(b) }

type S struct {
	I []net.IP
	J []B
}

func t(n string, f func() any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "ERR", r)
		}
	}()
	fmt.Println(n, f())
}

func main() {
	var s S
	d := []byte{1, 2, 3, 4}
	s.I = append(s.I, d)
	s.J = append(s.J, d)
	t("J", func() any { return s.J[0].N() })
	t("Jr", func() any { return fmt.Sprintf("%T %v", s.J[0], reflect.TypeOf(any(s.J[0]))) })
	var ips []net.IP
	ips = append(ips, d)
	t("v", func() any { return ips[0].String() })
	i2 := []net.IP{d}
	t("lit", func() any { return i2[0].String() })
	i2[0] = d
	t("set", func() any { return i2[0].String() })
	i2 = append(i2, d)
	t("app", func() any { return i2[1].String() })
	t("I", func() any { return s.I[0].String() })
}
