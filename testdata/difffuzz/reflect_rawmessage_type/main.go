package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
)

type U struct {
	I net.IP
	H http.Header
	V url.Values
	R json.RawMessage
}

func main() {
	t := reflect.TypeOf(U{})
	fmt.Println(t.Field(0).Type == reflect.TypeOf(net.IP{}), t.Field(1).Type == reflect.TypeOf(http.Header{}), t.Field(2).Type == reflect.TypeOf(url.Values{}))
	u := U{I: net.IP{1}, R: json.RawMessage("1")}
	fmt.Println(reflect.TypeOf(u.I) == reflect.TypeFor[net.IP](), reflect.TypeOf(u.R) == reflect.TypeFor[json.RawMessage]())
	fmt.Println(reflect.TypeOf(json.RawMessage("1")) == reflect.TypeFor[json.RawMessage]())
	fmt.Println(reflect.TypeOf(json.RawMessage(nil)) == reflect.TypeFor[json.RawMessage]())
	fmt.Println(reflect.TypeOf(json.RawMessage{}) == reflect.TypeFor[json.RawMessage]())
	fmt.Println(reflect.TypeOf([]json.RawMessage{}) == reflect.TypeFor[[]json.RawMessage]())
}
