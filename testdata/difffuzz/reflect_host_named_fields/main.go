// Kinds of json.RawMessage, net.IP, json.Delim and json.Number fields.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"reflect"
)

type S struct {
	R json.RawMessage
	I net.IP
	D json.Delim
	N json.Number
}

func main() {
	var s S
	t := reflect.TypeOf(s)
	v := reflect.ValueOf(&s).Elem()
	for i := range t.NumField() {
		f := t.Field(i)
		fmt.Println(f.Type, f.Type.Kind(), v.Field(i).Kind(), reflect.New(f.Type).Elem().Kind())
	}
	fmt.Println(reflect.TypeOf(json.RawMessage{}).Kind(), t.Field(0).Type.Elem(), v.Field(0).Len(), v.Field(0).IsNil())
	v.Field(0).SetBytes([]byte("12"))
	fmt.Println(string(s.R))
	v.Field(0).Set(reflect.ValueOf(json.RawMessage("x")))
	fmt.Println(string(s.R), reflect.DeepEqual(s.R, json.RawMessage("x")))
}
