// Type names spell an anonymous interface by its flattened method set.
package main

import (
	"fmt"
	"io"
	"reflect"
	"sort"
)

type private interface {
	private()
	String() string
}

type Getter[T any] interface{ Get(T) []T }

type Both interface {
	Getter[string]
	error
}

func generic[T any]() any {
	return []interface {
		Getter[T]
		Put(T)
	}{}
}

func main() {
	for _, v := range []any{
		[]interface{ io.Reader }{},
		[]interface {
			io.ReadCloser
			Name() string
		}{},
		[]interface {
			io.ReadCloser
			io.WriteCloser
		}{},
		[]interface{ private }{},
		[]interface{ fmt.Stringer }{},
		[]interface{ Both }{},
		[]interface{ sort.Interface }{},
		struct{ X interface{ io.Reader } }{},
		func(interface{ error }) {},
		map[string]interface{ interface{ F(int, ...string) } }{},
		[]interface{ interface{} }{},
		generic[int](),
		generic[Both](),
	} {
		fmt.Printf("%T\n", v)
		fmt.Println(reflect.TypeOf(v))
	}
	defer func() { fmt.Println(recover()) }()
	var x any = 1
	_ = x.(interface{ io.Reader })
}
