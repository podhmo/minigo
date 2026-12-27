// Every type that implements an interface converts to it.
package main

import (
	"errors"
	"fmt"
	"reflect"
)

type E struct{}

func (*E) Error() string { return "E" }

type Empty any

func main() {
	empty := reflect.TypeOf((*any)(nil)).Elem()
	named := reflect.TypeOf((*Empty)(nil)).Elem()
	err := reflect.TypeOf((*error)(nil)).Elem()
	str := reflect.TypeOf((*fmt.Stringer)(nil)).Elem()
	for _, x := range []any{1, "s", []any{1}, map[string]any{}, E{}, &E{}, errors.New("x"), uint64(3)} {
		t := reflect.TypeOf(x)
		fmt.Println(t, t.ConvertibleTo(empty), t.ConvertibleTo(named), t.ConvertibleTo(err), t.ConvertibleTo(str))
	}
	fmt.Println(err.ConvertibleTo(empty), empty.ConvertibleTo(err), empty.ConvertibleTo(reflect.TypeOf(1)))

	v := reflect.ValueOf(&E{}).Convert(err)
	fmt.Println(v.Kind(), v.Type(), v.Elem().Type(), v.Interface())
	w := reflect.ValueOf(3).Convert(empty)
	fmt.Println(w.Kind(), w.Type(), w.Elem().Type(), w.Interface())
}
