package main

import (
	"fmt"
	"math/big"
	"reflect"
	"time"
)

type E1 struct{ Name string }
type In struct {
	E1
	K int
}
type S struct {
	*In
	B   bool
	T   time.Time
	Foo struct{ Bar *int }
}
type D struct {
	*E1
	X int
}

func main() {
	var s S
	v := reflect.ValueOf(&s).Elem()
	fmt.Println(v.FieldByName("In").IsNil(), v.FieldByName("Foo").FieldByName("Bar").IsNil())
	v.Field(0).Set(reflect.New(v.Field(0).Type().Elem()))
	fmt.Println(v.FieldByName("Name").Kind(), v.FieldByName("K").Kind())
	v.FieldByName("Name").SetString("n")
	fmt.Println(s.Name, s.In.E1)
	d := reflect.ValueOf(&D{}).Elem()
	func() {
		defer func() { fmt.Println(recover()) }()
		fmt.Println(d.FieldByName("Name").Kind())
	}()
	t := v.FieldByName("T")
	fmt.Println(t.NumField(), t.Kind(), t.FieldByName("wall").Kind(), t.Field(1).Type(), t.FieldByName("zzz").IsValid(), t.FieldByName("loc").IsNil())
	for i := range t.NumField() {
		fmt.Println(t.Type().Field(i).Name, t.Field(i).CanSet(), t.Field(i).CanInterface())
	}
	fmt.Println(reflect.ValueOf(time.Unix(1, 5).UTC()).Field(0).Uint())
	r := big.NewRat(3, 2)
	fmt.Printf("%#v\n", r)
	q := new(big.Rat).SetFloat64(1.5)
	fmt.Println(reflect.DeepEqual(r, q))
	fmt.Printf("%#v %#v\n", q, *big.NewInt(255))
}
