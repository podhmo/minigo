// Method wrappers have symbols of their own; views of one variable are one map key.
package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"runtime"
	"time"
)

type Leaf struct{ n *int }

func (l Leaf) A()  {}
func (l *Leaf) B() {}

type Mid struct{ Leaf }
type Root struct{ Mid }
type M interface {
	MarshalYAML(context.Context) ([]byte, error)
}
type M1 interface{ MarshalYAML() ([]byte, error) }

func where(t reflect.Type, n string) {
	m, ok := t.MethodByName(n)
	if !ok {
		fmt.Println(t, n, "none")
		return
	}
	pc := m.Func.Pointer()
	f := runtime.FuncForPC(pc)
	file, _ := f.FileLine(pc)
	fmt.Println(t, n, f.Name(), filepath.Base(file))
}

func main() {
	for _, t := range []reflect.Type{reflect.TypeFor[Leaf](), reflect.TypeFor[*Leaf](), reflect.TypeFor[Mid](), reflect.TypeFor[*Mid](), reflect.TypeFor[Root](), reflect.TypeFor[*Root]()} {
		where(t, "A")
		where(t, "B")
	}
	// values as map keys
	var c struct{ F, G string }
	vals := map[reflect.Value]int{}
	vals[reflect.ValueOf(&c.F).Elem()] = 1
	cv := reflect.ValueOf(&c).Elem()
	fmt.Println(vals[cv.Field(0)], vals[cv.Field(1)], vals[reflect.ValueOf(&c.F).Elem()], vals[reflect.ValueOf(&c.F)])
	c.F = "changed"
	fmt.Println(vals[cv.Field(0)], cv.Field(0) == reflect.ValueOf(&c.F).Elem())
	arr := []int{1, 2}
	av := reflect.ValueOf(arr)
	vals[av.Index(1)] = 5
	fmt.Println(vals[reflect.ValueOf(&arr[1]).Elem()], vals[av.Index(0)])

	type Person struct {
		*Person `yaml:",omitempty,inline"`
		Name    string
	}
	d := &Person{Name: "a"}
	p := &Person{Person: d}
	var doc struct{ People []*Person }
	doc.People = []*Person{p}
	pv := reflect.ValueOf(doc).Field(0).Index(0)
	_, ok := pv.Interface().(M)
	fmt.Println(ok)
	fv := pv.Elem().Field(0)
	_, ok = fv.Interface().(M)
	fmt.Println(ok)
	_, ok = fv.Interface().(M1)
	fmt.Println(ok, fv.Type().Implements(reflect.TypeFor[M]()))
	switch fv.Interface().(type) {
	case M:
		fmt.Println("M")
	case time.Duration:
	default:
		fmt.Println("none")
	}

	type cont struct{ V *int }
	var x cont
	xv := reflect.ValueOf(&x).Elem().Field(0)
	nv := reflect.New(xv.Type()).Elem()
	fmt.Println(nv.IsNil(), nv.Kind())
	xv.Set(nv)
	fmt.Println(x.V == nil, x.V == (*int)(nil), x.V != (*int)(nil))
	xv.Set(nv.Convert(xv.Type()))
	fmt.Println(x.V == nil, x.V == (*int)(nil), x.V != (*int)(nil))

	for _, u := range []any{uint64(math.MaxUint64), uint(math.MaxUint), uint8(200), -5, int64(math.MinInt64), 2.75, float32(1.5)} {
		v := reflect.ValueOf(u)
		fmt.Println(v.Convert(reflect.TypeFor[float64]()), v.Convert(reflect.TypeFor[float32]()), v.Convert(reflect.TypeFor[int8]()))
	}
	fmt.Println(reflect.ValueOf(1e19).Convert(reflect.TypeFor[uint64]()))
	type W struct{ T time.Time }
	w := reflect.ValueOf(&W{}).Elem()
	fmt.Println(w.Field(0).NumField(), w.Field(0).Field(0), w.Field(0).Field(0).CanSet(), w.Field(0).Field(0).CanInterface())
	w = reflect.ValueOf(W{T: time.Unix(1, 5)})
	fmt.Println(w.Field(0).NumField(), w.Field(0).Field(0), w.Field(0).Field(2).IsNil())
}
