// Fields of type json.RawMessage and net.IP are slices.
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
	L []net.IP
}

func main() {
	s := S{R: json.RawMessage("abc"), I: net.IP{1, 2, 3, 4}, L: []net.IP{{9, 9, 9, 9}, nil}}
	v := reflect.ValueOf(s)
	fmt.Println(v.Field(0).Len(), v.Field(0).CanSet(), v.Field(1).Index(2), v.Field(2).Index(0).Len(), v.Field(2).Index(1).IsNil())
	fmt.Println(reflect.DeepEqual(s, S{R: json.RawMessage("abc"), I: net.IP{1, 2, 3, 4}, L: []net.IP{{9, 9, 9, 9}, nil}}), reflect.DeepEqual(s.I, net.IP(nil)))
	p := reflect.ValueOf(&s).Elem()
	q := p.Field(0).Addr().Interface().(*json.RawMessage)
	*q = json.RawMessage("zz")
	fmt.Println(p.Field(0).Len(), string(p.Field(0).Bytes()))
	p.Field(1).Index(0).SetUint(77)
	fmt.Println(s.I, v.Field(1).Index(0))
	s.I = nil
	fmt.Println(p.Field(1).IsNil(), p.Field(1).IsZero())
	fmt.Println(reflect.TypeOf(s.I) == p.Field(1).Type(), p.Field(1).Type().ConvertibleTo(reflect.TypeOf([]byte{})), p.Field(1).Type().Name())
	b, _ := json.Marshal(map[string]any{"r": json.RawMessage("[1]")})
	fmt.Println(string(b))
	p.Field(1).Set(reflect.AppendSlice(p.Field(1), reflect.ValueOf(net.IP{8, 8, 8, 8})))
	fmt.Println(s.I)
	fmt.Println(reflect.Copy(p.Field(1), reflect.ValueOf(net.IP{7, 7})), s.I)
	c := reflect.ValueOf([]byte("cv")).Convert(p.Field(0).Type())
	p.Field(0).Set(c)
	fmt.Println(string(s.R))
	fmt.Println(p.Field(0).MethodByName("MarshalJSON").IsValid(), p.Field(1).MethodByName("String").Call(nil)[0])
	defer func() { fmt.Println(recover()) }()
	v.Field(0).SetBytes(nil)
}
