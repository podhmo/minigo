package main

import (
	"fmt"
	"reflect"
)

type R struct {
	V []int
	S []string
	P []*int
}

func main() {
	r := R{}
	for f := range 3 {
		for _, n := range []int{1, 6, 3} {
			o := reflect.ValueOf(&r).Elem().Field(f)
			fmt.Println(o.Len(), o.Cap(), o.IsNil())
			if n > o.Cap() {
				nw := reflect.MakeSlice(o.Type(), o.Len(), n+2)
				reflect.Copy(nw, o)
				o.Set(nw)
			}
			o.SetLen(n)
			fmt.Println(o.Len(), o.Cap(), o, o.Index(n-1).IsValid(), o.Index(n-1).CanSet())
			if f == 0 {
				o.Index(n - 1).SetInt(int64(n))
			}
		}
	}
	fmt.Println(r)
	s := make([]int, 2, 8)
	v := reflect.ValueOf(&s).Elem()
	v.SetLen(5)
	fmt.Println(s, v.Index(4))
	v.SetCap(6)
	fmt.Println(cap(s))
	s = append(s, 7)
	fmt.Println(s, v.Len())
	fmt.Println(reflect.ValueOf(s).Slice(1, 6), reflect.ValueOf(s).Slice3(1, 2, 6).Cap())
}
