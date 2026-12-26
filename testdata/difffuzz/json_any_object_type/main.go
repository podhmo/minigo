package main

import (
	v1 "encoding/json"
	"fmt"
	"reflect"
)

func main() {
	var x any
	v1.Unmarshal([]byte(`{"a":1,"b":[1,{"c":null}]}`), &x)
	fmt.Printf("%T %#v %v\n", x, x, x)
	switch y := x.(type) {
	case map[any]any:
		fmt.Println("anyany")
	case map[string]any:
		fmt.Printf("%T %T %d\n", y["b"], y["b"].([]any)[1], len(y))
	}
	fmt.Println(reflect.TypeOf(x), reflect.TypeOf(x.(map[string]any)), reflect.DeepEqual(x, map[string]any{"a": 1.0, "b": []any{1.0, map[string]any{"c": nil}}}))
	fmt.Println(reflect.TypeOf(x.(map[string]any)["b"]))
	_, ok := x.(map[string]int)
	fmt.Println(ok)
	var s struct {
		M any
		N map[string]any
	}
	v1.Unmarshal([]byte(`{"M":{"a":1},"N":{"b":{"q":[]}}}`), &s)
	fmt.Println(reflect.TypeOf(s.M), reflect.TypeOf(s.N["b"]), reflect.ValueOf(s.N["b"]).MapIndex(reflect.ValueOf("q")).Elem().Type())
}
