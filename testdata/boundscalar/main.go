// Package main asks reflect for the type of a host scalar whose type has
// no binding, by two routes.
package main

import (
	"fmt"
	"reflect"

	"example.com/host"
)

func Types() string {
	a := []any{host.Level}
	elem, direct := reflect.ValueOf(a).Index(0).Elem().Type(), reflect.TypeOf(host.Level)
	return fmt.Sprint(elem == direct, elem, direct, elem.PkgPath() == direct.PkgPath(), elem.Name())
}
