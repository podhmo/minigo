// Host code that keeps a struct holding an array keeps the value it was
// given, whatever the variable is assigned later.
package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"text/template"
)

type T struct{ A [1]int }
type E struct{ T }

func (e E) Error() string { return fmt.Sprint(e.A) }

func (t T) Get(int) string { return fmt.Sprint(t.A) }

type key struct{ A [1]int }

func main() {
	s, e, k := T{[1]int{1}}, E{T{[1]int{1}}}, key{[1]int{1}}
	p := sync.Pool{}
	p.Put(s)
	j := errors.Join(e, e)
	w := fmt.Errorf("w: %w", e)
	c, cancel := context.WithCancelCause(context.Background())
	cancel(e)
	ctx := context.WithValue(context.Background(), k, s)
	rv := reflect.ValueOf(s)
	rf := rv.Field(0)
	rp := reflect.New(rv.Type())
	rp.Elem().Set(rv)
	rs := slices.Repeat([]T{s}, 2)
	rs = slices.Insert(rs, 0, s)
	rs = append(rs, s)
	rs = slices.Concat(rs, []T{s})
	once := sync.OnceValue(func() T { return s })
	first := once()
	m := map[key]int{k: 1}
	f := s.Get
	tm := template.Must(template.New("x").Parse("{{.A}}"))
	s, e, k = T{[1]int{2}}, E{T{[1]int{2}}}, key{[1]int{2}}
	fmt.Println(p.Get(), j, w, context.Cause(c), ctx.Value(key{[1]int{1}}), ctx.Value(k))
	fmt.Println(rv.Interface(), rf.Interface(), rp.Elem().Interface(), rs, first, once(), m, f(0))
	var sb strings.Builder
	tm.Execute(&sb, s)
	fmt.Println(sb.String())
}
