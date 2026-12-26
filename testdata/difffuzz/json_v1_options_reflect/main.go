package main

import (
	v1 "encoding/json"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
)

func main() {
	var dst int
	e1 := v1.Unmarshal([]byte("{"), &dst)
	e2 := json.Unmarshal([]byte("{"), &dst, v1.DefaultOptionsV1())
	t1, t2 := reflect.TypeOf(e1), reflect.TypeOf(e2)
	fmt.Println(t1, t2, t1 == t2, t1.Elem() == t2.Elem(), t2 == reflect.TypeFor[*v1.SyntaxError]())
	e1 = v1.Unmarshal([]byte(`"a"`), &dst)
	e2 = json.Unmarshal([]byte(`"a"`), &dst, v1.DefaultOptionsV1())
	t1, t2 = reflect.TypeOf(e1), reflect.TypeOf(e2)
	fmt.Println(t1, t2, t1 == t2, t1.Elem() == t2.Elem(), t2 == reflect.TypeFor[*v1.UnmarshalTypeError]())
	seen := map[reflect.Type]int{t1: 1}
	seen[t2]++
	fmt.Println(len(seen), t2.Elem().NumField(), t2.Elem().Name(), t2.Elem().PkgPath())
	v := reflect.ValueOf(e2).Elem()
	fmt.Println(v.Type(), v.Kind(), v.NumField(), v.FieldByName("Value"), v.FieldByName("Offset"))
	var u *v1.UnmarshalTypeError
	fmt.Println(errors.As(e2, &u), u.Value, reflect.TypeOf([]any{e1, e2}[1]) == t1)
	o, ok := json.GetOption(v1.DefaultOptionsV1(), v1.FormatDurationAsNano)
	fmt.Println(o, ok, reflect.TypeFor[v1.Options]() == reflect.TypeFor[json.Options]())
	fmt.Println(t2.NumMethod(), t2.Method(0).Name, t2.Implements(reflect.TypeFor[error]()))
	fmt.Printf("%T %T\n", e1, e2)
}
