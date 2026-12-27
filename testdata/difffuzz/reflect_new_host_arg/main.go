// A pointer from reflect.New reaches a host method, and its writes come back.
package main

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
)

func put(w io.Writer) { io.WriteString(w, "put") }
func main() {
	src := reflect.ValueOf(bytes.NewBufferString("abc"))
	dst := reflect.New(src.Type().Elem())
	out := src.MethodByName("WriteTo").Call([]reflect.Value{dst})
	fmt.Println(out[0].Int(), out[1].IsNil(), dst.Interface().(*bytes.Buffer).String())
	d2 := reflect.New(reflect.TypeOf(bytes.Buffer{}))
	reflect.ValueOf(put).Call([]reflect.Value{d2})
	reflect.ValueOf(fmt.Fprintf).Call([]reflect.Value{d2, reflect.ValueOf("%d"), reflect.ValueOf(3)})
	n, _ := io.Copy(d2.Interface().(io.Writer), strings.NewReader("zz"))
	fmt.Println(n, d2.Interface())
}
