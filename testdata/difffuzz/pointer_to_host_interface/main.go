// The pointer to a variable that gets its interface type from a host function,
// a host field or a case of a type switch has that type.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"time"
)

func is[T any](v any) bool { _, ok := v.(*T); return ok }

type D time.Duration

func (D) String() string { return "d" }

func main() {
	ctx := context.Background()
	fmt.Println(is[context.Context](&ctx), is[any](&ctx), is[fmt.Stringer](&ctx))
	c2, cancel := context.WithCancel(ctx)
	defer cancel()
	fmt.Println(is[context.Context](&c2), is[any](&c2), is[context.CancelFunc](&cancel), is[any](&cancel))
	err := errors.New("x")
	fmt.Println(is[error](&err), is[any](&err), is[fmt.Stringer](&err))
	f, err2 := os.Open("/nonexistent")
	fmt.Println(is[error](&err2), is[*os.File](&f), is[any](&f), is[io.Reader](&f))
	mr := io.MultiReader()
	fmt.Println(is[io.Reader](&mr), is[io.Writer](&mr), is[any](&mr))
	val := ctx.Value(1)
	fmt.Println(is[any](&val), is[error](&val))
	lr := io.LimitedReader{R: strings.NewReader("a")}
	r := lr.R
	fmt.Println(is[io.Reader](&lr.R), is[any](&lr.R), is[io.Reader](&r), is[any](&r))
	rt := reflect.TypeOf(1)
	fmt.Println(is[reflect.Type](&rt), is[any](&rt))
	args := []error{err}
	e0 := args[0]
	fmt.Println(is[error](&args[0]), is[error](&e0), is[any](&e0))
	var x any = D(1)
	s, ok := x.(fmt.Stringer)
	fmt.Println(is[fmt.Stringer](&s), is[any](&s), ok)
	switch v := x.(type) {
	case fmt.Stringer:
		fmt.Println(is[fmt.Stringer](&v), is[any](&v), is[D](&v))
	}
	x = err
	switch v := x.(type) {
	case fmt.Stringer:
	case interface{ Error() string }:
		fmt.Println(is[interface{ Error() string }](&v), is[any](&v))
	}
	x = time.Second
	switch v := x.(type) {
	case time.Duration:
		p := &v
		*p = 3
		fmt.Printf("%T %v %v\n", v, is[time.Duration](p), is[any](p))
	}
	x = ctx
	switch v := x.(type) {
	case context.Context:
		fmt.Println(is[context.Context](&v), is[any](&v))
	}
}
