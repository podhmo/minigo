package main

import (
	"fmt"
	"reflect"
	"time"
	"unsafe"
)

type MW map[string]*int
type SS []string
type T struct {
	m  MW
	s  SS
	t  time.Time
	tp *time.Time
	d  time.Duration
	st reflect.Kind
}
type P *P
type S []S
type M map[int]M

func get(v reflect.Value, i int, addr bool) reflect.Value {
	f := v.Type().Field(i)
	ve := reflect.NewAt(f.Type, unsafe.Pointer(uintptr(unsafe.Pointer(v.UnsafeAddr()))+f.Offset)).Elem()
	if !addr {
		return reflect.ValueOf(ve.Interface()).Convert(f.Type)
	}
	return ve
}
func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "PANIC", r)
		}
	}()
	f()
}

func main() {
	now := time.Unix(5, 0).UTC()
	for _, tv := range []T{{MW{"a": nil}, SS{"x"}, now, &now, 3, reflect.Int}, {}} {
		vx := reflect.New(reflect.TypeOf(tv)).Elem()
		vx.Set(reflect.ValueOf(tv))
		for i := range vx.NumField() {
			for _, addr := range []bool{true, false} {
				try(vx.Type().Field(i).Name, func() {
					v := get(vx, i, addr)
					fmt.Println(v.Type(), v.Kind(), v.CanAddr())
					switch v.Kind() {
					case reflect.Map:
						fmt.Println(v.IsNil(), v.MapKeys(), v.Len())
						for _, k := range v.MapKeys() {
							fmt.Println(v.MapIndex(k).IsNil())
						}
						it := v.MapRange()
						for it.Next() {
							fmt.Println(it.Key())
						}
					case reflect.Slice:
						fmt.Println(v.IsNil(), v.Len(), v.Cap())
						for j := range v.Len() {
							fmt.Println(v.Index(j))
						}
					case reflect.Pointer:
						fmt.Println(v.IsNil())
					default:
						fmt.Println(v.Interface())
					}
				})
			}
		}
	}
	var p P
	p = &p
	s := S{nil}
	s[0] = s
	m := M{}
	m[0] = m
	for _, x := range []any{p, s, m, new(P)} {
		try("cyc", func() {
			v := reflect.ValueOf(x)
			fmt.Println(v.Type(), v.Kind(), v.Type().Elem(), v.Type().Elem().Kind(), v.Type().Elem() == v.Type())
			if v.Kind() == reflect.Pointer {
				v = v.Elem()
				fmt.Println(v.Type(), v.Kind(), v.IsNil())
			} else if v.Kind() == reflect.Slice {
				v = v.Index(0)
				fmt.Println(v.Type(), v.Kind(), v.IsNil())
			} else {
				v = v.MapIndex(v.MapKeys()[0])
				fmt.Println(v.Type(), v.Kind(), v.IsNil())
			}
		})
	}
}
