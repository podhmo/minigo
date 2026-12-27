// A context satisfies the parameter type context.Context of a reflected call.
package main

import (
	"context"
	"fmt"
	"reflect"
)

type E struct {
	Fn func(context.Context, int) int
}

func g(c context.Context) string { return "ok" }
func main() {
	ct := reflect.TypeOf((*context.Context)(nil)).Elem()
	t := reflect.TypeOf(E{}).Field(0).Type
	fmt.Println(t.In(0), t.In(0) == ct, t.In(0).Implements(ct), t.In(0).String() == "context.Context", ct.Implements(t.In(0)))
	fmt.Println(reflect.TypeOf(g).In(0) == ct, reflect.TypeOf(context.Background()).Implements(ct))
	ctx := context.WithValue(context.Background(), "k", "v")
	fmt.Println(reflect.TypeOf(ctx).Implements(ct), reflect.ValueOf(g).Call([]reflect.Value{reflect.ValueOf(ctx)})[0])
	m := map[string]any{"ctx": ctx}
	v := reflect.ValueOf(m).MapIndex(reflect.ValueOf("ctx"))
	fmt.Println(v.Elem().Type(), v.Kind(), v.Elem().Kind(), v.Elem().Type().Implements(ct))
	fmt.Println(reflect.TypeOf(ctx), reflect.TypeOf(ctx).AssignableTo(ct))
	u := reflect.ValueOf(ctx)
	for u.Kind() == reflect.Ptr || u.Kind() == reflect.Interface {
		u = u.Elem()
	}
	fmt.Println(u.Kind(), u.Type())
}
