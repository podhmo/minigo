// A reflect.Value read through an unexported field can be looked at, not changed, sent, called or copied.
package main

import (
	"fmt"
	"net/http"
	"reflect"
)

type T struct {
	m  map[string]int
	s  []int
	c  chan int
	f  func(int) int
	p  *int
	i  any
	h  http.Header
	a  [2]int
	st struct{ X int }
}

func try(name string, f func() any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic:", r)
		}
	}()
	fmt.Println(name, f())
}

func main() {
	n := 1
	t := &T{map[string]int{"a": 1}, []int{1}, make(chan int, 2), func(i int) int { return i }, &n, 5, http.Header{"A": {"b"}}, [2]int{1, 2}, struct{ X int }{3}}
	t.c <- 1
	v := reflect.ValueOf(t).Elem()
	m, s, c, f, p, i, h, a, st := v.Field(0), v.Field(1), v.Field(2), v.Field(3), v.Field(4), v.Field(5), v.Field(6), v.Field(7), v.Field(8)
	k := reflect.ValueOf("a")
	one := reflect.ValueOf(1)
	pub := reflect.ValueOf(map[string]int{"a": 1})
	try("mapindex", func() any { return m.MapIndex(k).CanInterface() })
	try("mapkeys", func() any { return m.MapKeys()[0].CanInterface() })
	try("mapkeys use", func() any { return pub.MapIndex(m.MapKeys()[0]).CanInterface() })
	try("iter", func() any {
		it := m.MapRange()
		it.Next()
		return fmt.Sprint(it.Key().CanInterface(), it.Value().CanInterface())
	})
	try("setiterkey", func() any {
		it := m.MapRange()
		it.Next()
		var x string
		reflect.ValueOf(&x).Elem().SetIterKey(it)
		return x
	})
	try("setitervalue", func() any {
		it := m.MapRange()
		it.Next()
		var x int
		reflect.ValueOf(&x).Elem().SetIterValue(it)
		return x
	})
	try("setmapindex", func() any { m.SetMapIndex(k, one); return nil })
	try("setmapindex del", func() any { m.SetMapIndex(k, reflect.Value{}); return nil })
	try("setmapindex key", func() any { pub.SetMapIndex(m.MapKeys()[0], one); return nil })
	try("setmapindex val", func() any { pub.SetMapIndex(k, m.MapIndex(k)); return nil })
	try("clear", func() any { m.Clear(); return m.Len() })
	try("index", func() any { return fmt.Sprint(s.Index(0).CanSet(), s.Index(0).CanInterface()) })
	try("append", func() any { return reflect.Append(s, one).Len() })
	try("append val", func() any { return reflect.Append(reflect.ValueOf([]int{}), s.Index(0)).Len() })
	try("appendslice", func() any { return reflect.AppendSlice(reflect.ValueOf([]int{}), s).Len() })
	try("copy", func() any { return reflect.Copy(reflect.ValueOf([]int{0}), s) })
	try("copy dst", func() any { return reflect.Copy(s, reflect.ValueOf([]int{0})) })
	try("recv", func() any { _, ok := c.Recv(); return ok })
	try("tryrecv", func() any { _, ok := c.TryRecv(); return ok })
	try("send", func() any { c.Send(one); return nil })
	try("trysend", func() any { return c.TrySend(one) })
	try("send val", func() any {
		reflect.ValueOf(make(chan int, 1)).Send(p.Elem())
		return nil
	})
	try("close", func() any { c.Close(); return nil })
	try("call", func() any { return f.Call([]reflect.Value{one})[0] })
	try("call arg", func() any {
		return reflect.ValueOf(func(i int) int { return i }).Call([]reflect.Value{p.Elem()})[0]
	})
	try("elem", func() any { return fmt.Sprint(p.Elem().CanSet(), p.Elem().CanInterface(), i.Elem().CanInterface()) })
	try("setint", func() any { p.Elem().SetInt(3); return nil })
	try("header", func() any { return h.MapIndex(h.MapKeys()[0]).CanInterface() })
	try("header set", func() any { h.SetMapIndex(reflect.ValueOf("Q"), reflect.ValueOf([]string{"x"})); return nil })
	try("header method", func() any { return h.MethodByName("Get").Call([]reflect.Value{k})[0] })
	try("array", func() any { return fmt.Sprint(a.Index(0).CanSet(), a.Slice(0, 1).CanInterface()) })
	try("struct", func() any { return fmt.Sprint(st.Field(0).CanSet(), st.Field(0).CanInterface()) })
	try("convert", func() any { return p.Elem().Convert(reflect.TypeOf(int64(0))).CanInterface() })
	try("equal", func() any { return p.Elem().Equal(one) })
	try("grow", func() any { s.Grow(3); return nil })
	try("addr", func() any { return p.Elem().Addr().CanInterface() })
	try("seq", func() any {
		for x := range s.Seq2() {
			return x.CanInterface()
		}
		return nil
	})
	try("seq2", func() any {
		for _, x := range s.Seq2() {
			return x.CanInterface()
		}
		return nil
	})
	try("seq map", func() any {
		for x, y := range m.Seq2() {
			return fmt.Sprint(x.CanInterface(), y.CanInterface())
		}
		return nil
	})
	fmt.Println(*t.p, t.s, t.a)
}
