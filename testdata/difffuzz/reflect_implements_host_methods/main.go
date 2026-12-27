// Implements compares signatures that spell anonymous types, as Done() <-chan struct{}.
package main

import (
	"context"
	"fmt"
	"reflect"
	"time"
)

type A interface{ Deadline() (time.Time, bool) }
type B interface{ Done() <-chan struct{} }
type C interface{ Err() error }
type D interface{ Value(any) any }

func main() {
	for _, t := range []reflect.Type{reflect.TypeFor[A](), reflect.TypeFor[B](), reflect.TypeFor[C](), reflect.TypeFor[D](), reflect.TypeFor[context.Context]()} {
		fmt.Println(t, reflect.TypeOf(context.Background()).Implements(t), reflect.TypeOf(context.WithValue(context.Background(), "a", 1)).Implements(t))
	}
	fmt.Println(reflect.TypeFor[context.Context]().NumMethod(), reflect.TypeOf(context.Background()).NumMethod())
}
