// Complex values set through reflect equal constants.
package main

import (
	"fmt"
	"reflect"
	"strconv"
)

type S struct {
	A complex64
	B complex128
	C any
	F float32
}

func main() {
	var s S
	v := reflect.ValueOf(&s).Elem()
	v.Field(0).SetComplex(1 + 2i)
	v.Field(1).SetComplex(1 + 2i)
	v.Field(3).SetFloat(1.5)
	fmt.Println(s.A == 1+2i, s.B == 1+2i, any(s.A) == any(complex64(1+2i)), any(s.B) == any(1+2i), any(s.F) == any(float32(1.5)))
	fmt.Println(reflect.DeepEqual(s, S{A: 1 + 2i, B: 1 + 2i, F: 1.5}), v.Field(0).Interface() == any(complex64(1+2i)), v.Field(1).Interface() == any(complex128(1+2i)))
	c, _ := strconv.ParseComplex("1+2i", 64)
	var x any = complex64(c)
	fmt.Println(x == any(complex64(1+2i)), any(c) == any(complex128(1+2i)))
	fmt.Println(reflect.ValueOf(c).Convert(reflect.TypeFor[complex64]()).Interface() == any(complex64(1+2i)))
	w := reflect.New(reflect.TypeFor[complex64]()).Elem()
	w.SetComplex(c)
	fmt.Printf("%T %v %v\n", w.Interface(), w.Interface() == any(complex64(1+2i)), reflect.DeepEqual(w.Interface(), complex64(1+2i)))
	m := map[string]any{"a": complex64(1 + 2i), "b": complex128(1 + 2i)}
	n := map[string]any{"a": w.Interface(), "b": c}
	fmt.Println(reflect.DeepEqual(m, n))
	r := reflect.ValueOf(s)
	o := reflect.New(r.Type()).Elem()
	for i := range r.NumField() {
		o.Field(i).Set(r.Field(i))
	}
	fmt.Println(o.Interface() == any(s), reflect.DeepEqual(o.Interface(), s))
	z := reflect.New(reflect.TypeFor[complex64]()).Elem()
	z.Set(reflect.ValueOf(complex64(c)))
	fmt.Println(z.Interface() == any(complex64(1+2i)), z.Complex() == c)
}
