package main

import (
	"errors"
	"fmt"
	"io"
	"reflect"
)

type my struct{}

func (my) Error() string { return "my" }

var errT = reflect.TypeOf((*error)(nil)).Elem()

func main() {
	for _, e := range []error{errors.New("test"), io.EOF, my{}, &my{}} {
		v := reflect.ValueOf(e)
		fmt.Println(v.Type())
		c := v.Convert(errT)
		fmt.Println(c.IsValid())
		fmt.Println(c.Kind())
		fmt.Println(c.Type(), c.Elem().Type(), c.Interface() == e)
	}
	c := reflect.ValueOf(5).Convert(reflect.TypeOf((*any)(nil)).Elem())
	fmt.Println(c.Type(), c.Elem().Type())
}
