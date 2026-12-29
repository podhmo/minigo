package main

import (
	"fmt"
	"reflect"
	"time"
)

type My int64

func main() {
	d := time.Second
	v := reflect.New(reflect.TypeOf(d))
	v.Elem().SetInt(int64(d))
	p := v.Interface().(*time.Duration)
	fmt.Println(*p == d, reflect.DeepEqual(*p, d), reflect.DeepEqual(p, &d), reflect.DeepEqual(&d, p))
	fmt.Printf("%T %v %T\n", p, *p, *p)
	m := My(3)
	w := reflect.New(reflect.TypeOf(m))
	w.Elem().SetInt(3)
	fmt.Println(reflect.DeepEqual(w.Interface(), &m))
	x := reflect.New(reflect.TypeOf(time.March))
	x.Elem().SetInt(3)
	mo := time.March
	fmt.Println(reflect.DeepEqual(x.Interface(), &mo))
	type S struct {
		P *time.Duration
		Q []*time.Duration
	}
	fmt.Println(reflect.DeepEqual(S{p, []*time.Duration{p}}, S{&d, []*time.Duration{&d}}))
	t := time.Unix(0, 0)
	tp := reflect.New(reflect.TypeOf(t))
	tp.Elem().Set(reflect.ValueOf(t))
	fmt.Println(reflect.DeepEqual(tp.Interface(), &t))
}
