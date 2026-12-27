// reflect.Value.SetInt, SetUint and SetFloat cut the value to the width of the
// variable.
package main

import (
	"fmt"
	"reflect"
)

type B uint8

func main() {
	var u8 uint8
	var i8 int8
	var i16 int16
	var u32 uint32
	var f32 float32
	var b B
	s := make([]byte, 2)
	reflect.ValueOf(&u8).Elem().SetUint(0x1ff)
	reflect.ValueOf(&b).Elem().SetUint(0x1fe)
	reflect.ValueOf(&i8).Elem().SetInt(200)
	reflect.ValueOf(&i16).Elem().SetInt(1 << 20)
	reflect.ValueOf(&u32).Elem().SetUint(1<<40 + 7)
	reflect.ValueOf(&f32).Elem().SetFloat(0.1)
	reflect.ValueOf(s).Index(0).SetUint(0xbae39fd13591afb3)
	p := reflect.New(reflect.TypeOf(uint8(0))).Elem()
	p.SetUint(0xbae39fd13591afb3)
	fmt.Println(u8, b, i8, i16, u32, f32, s, p.Uint(), p.Interface(), float64(f32))
	ms := reflect.MakeSlice(reflect.TypeOf([]byte{}), 2, 2)
	ms.Index(1).SetUint(0xffff01)
	fmt.Println(ms.Interface())
}
