package main

import (
	v1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
)

type printable interface {
	String() string
	json.MarshalerTo
}
type ints interface {
	Int64() (int64, error)
	json.MarshalerTo
}
type wrong interface {
	String() int
	json.MarshalerTo
}

func main() {
	dec := v1.NewDecoder(strings.NewReader(`{"a":12.50,"b":[1,2.0],"c":"s"} 7.0`))
	dec.UseNumber()
	var x, y any
	fmt.Println(dec.Decode(&x), dec.Decode(&y))
	b, err := json.Marshal(x, json.Deterministic(true))
	fmt.Println(string(b), err)
	b, err = json.Marshal(y)
	fmt.Println(string(b), err)
	b, err = json.Marshal(&y)
	fmt.Println(string(b), err)
	n := x.(map[string]any)["a"].(v1.Number)
	b, err = json.Marshal(n)
	fmt.Println(string(b), err)
	b, err = json.Marshal(struct{ N any }{y})
	fmt.Println(string(b), err)
	_, ok := y.(json.MarshalerTo)
	_, ok1 := y.(printable)
	_, ok2 := any(&n).(ints)
	_, ok3 := y.(json.UnmarshalerFrom)
	fmt.Println(ok, ok1, ok2, ok3)
	for _, t := range []reflect.Type{reflect.TypeOf(y), reflect.TypeOf(n), reflect.TypeOf(&n), reflect.TypeFor[v1.Number]()} {
		fmt.Println(t, t.Implements(reflect.TypeFor[printable]()), t.Implements(reflect.TypeFor[ints]()), t.Implements(reflect.TypeFor[wrong]()),
			t.Implements(reflect.TypeFor[json.UnmarshalerFrom]()), t.Implements(reflect.TypeFor[fmt.Stringer]()), t.Implements(reflect.TypeFor[error]()))
	}
	fmt.Println(reflect.TypeOf(y) == reflect.TypeOf(n), reflect.TypeOf(y) == reflect.TypeFor[v1.Number](), reflect.ValueOf(y).String(), reflect.ValueOf(y).Interface() == y)
	var p printable = y.(v1.Number)
	var sb strings.Builder
	fmt.Println(p.String(), p.MarshalJSONTo(jsontext.NewEncoder(&sb)), sb.String())
	if m, ok := y.(json.MarshalerTo); ok {
		fmt.Println(m.MarshalJSONTo(jsontext.NewEncoder(&sb)), sb.String())
	}
	m := reflect.ValueOf(y).MethodByName("String")
	fmt.Println(m.Call(nil)[0], reflect.TypeOf(y).Name())
}
