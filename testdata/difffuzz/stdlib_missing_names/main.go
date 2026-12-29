package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	ht "html/template"
	"io"
	"net"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"text/template"
	"time"
)

type S struct {
	A int
	B string
}
type In struct {
	X, Y int
	Z    string `k:"v"`
}
type Mid struct {
	In
	Y string
	w int
}
type Out struct {
	*Mid
	X   string
	In2 In
	E   error
}
type T struct {
	r  *strings.Replacer
	pr *io.PipeReader
	pw *io.PipeWriter
}
type W struct{ b []byte }

func (w *W) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }
func (s S) M(x int) string               { return fmt.Sprint(s.A + x) }
func (s S) N()                           {}

type Fm struct{}

func (Fm) Format(s fmt.State, v rune) { io.WriteString(s, fmt.FormatString(s, v)) }

type Lv int

func (l Lv) String() string { return "<lv>" }
func try(n string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	f()
}
func main() {
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Out]()) {
		fmt.Println(f.Name, f.Index, f.Type, f.Tag, f.Anonymous, f.IsExported())
	}
	fs := reflect.VisibleFields(reflect.TypeFor[time.Time]())
	fmt.Println(len(fs), fs[0].Name)
	fmt.Printf("%T %d\n", fs, len(reflect.VisibleFields(reflect.TypeFor[struct{}]())))
	try("vf", func() { reflect.VisibleFields(reflect.TypeFor[int]()) })
	l := []S{{1, "a"}, {2, "b"}, {3, "c"}}
	p := &l[0]
	sw := reflect.Swapper(l)
	sw(0, 2)
	fmt.Println(l, *p)
	a := []any{1, nil, "x"}
	reflect.Swapper(a)(0, 1)
	fmt.Println(a...)
	bs := []byte("abc")
	reflect.Swapper(bs)(0, 2)
	fmt.Println(string(bs))
	st := []string{"p", "q"}
	reflect.Swapper(st)(1, 0)
	fmt.Println(st)
	pp := []*S{{1, "a"}, nil}
	reflect.Swapper(pp)(0, 1)
	fmt.Println(pp[0] == nil, pp[1].A)
	ds := []time.Duration{1, 2}
	reflect.Swapper(ds)(0, 1)
	fmt.Println(ds)
	try("sw", func() { reflect.Swapper(3) })
	try("sw", func() { sw(0, 3) })
	var ms []reflect.Method
	ty := reflect.TypeFor[S]()
	for i := range ty.NumMethod() {
		ms = append(ms, ty.Method(i))
	}
	for _, m := range ms {
		fmt.Println(m.Name, m.Type, m.Index, m.IsExported())
	}
	mm := map[string]reflect.Method{}
	m, ok := ty.MethodByName("M")
	mm["M"] = m
	fmt.Println(ok, mm["M"].Func.Call([]reflect.Value{reflect.ValueOf(S{A: 3}), reflect.ValueOf(4)})[0])
	var zm reflect.Method
	fmt.Println(zm.Name == "", zm.Index)
	f := func(m reflect.Method) string { return m.Name }
	fmt.Println(f(m), reflect.TypeOf(m))
	t := T{r: strings.NewReplacer("a", "b")}
	fmt.Println(t.r.Replace("aa"))
	t.pr, t.pw = io.Pipe()
	go func() { fmt.Fprint(t.pw, "hi"); t.pw.Close() }()
	b, _ := io.ReadAll(t.pr)
	fmt.Println(string(b))
	var rd io.Reader = t.pr
	_, ok = rd.(*io.PipeReader)
	fmt.Println(ok)
	ch := make(chan os.Signal, 1)
	var sg os.Signal = os.Interrupt
	fmt.Println(sg, len(ch))
	sigs := []os.Signal{os.Interrupt, os.Kill}
	fmt.Println(sigs)
	fmt.Println(net.MX{Host: "h", Pref: 1}, &net.SRV{Target: "t", Port: 2}, net.UnknownNetworkError("x"), net.NS{Host: "n"})
	mr, err := regexp.MatchReader("a+", strings.NewReader("baa"))
	fmt.Println(mr, err)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	func() {
		defer func() { e := recover().(error); var te *runtime.TypeAssertionError; fmt.Println(errors.As(e, &te), e) }()
		var x any = 1
		_ = x.(string)
	}()
	func() {
		defer func() { e := recover().(error); var te *runtime.PanicNilError; fmt.Println(errors.As(e, &te), e) }()
		panic(nil)
	}()
	var ue *json.InvalidUTF8Error
	fmt.Println(errors.As(errors.New("x"), &ue))
	fmt.Printf("%v|%+v|%#x|%-5.2f\n", Fm{}, Fm{}, Fm{}, Fm{})
	var bb bytes.Buffer
	w := &W{}
	template.HTMLEscape(&bb, []byte("<a>"))
	template.JSEscape(w, []byte("'x'"))
	ht.HTMLEscape(w, []byte("<b>"))
	ht.JSEscape(&bb, []byte("\""))
	fmt.Println(bb.String(), string(w.b))
	for _, fn := range []func(...any) string{template.HTMLEscaper, template.JSEscaper, template.URLQueryEscaper, ht.HTMLEscaper, ht.JSEscaper, ht.URLQueryEscaper} {
		fmt.Println(fn("<a b>"), fn(1, 2), fn("a", 1, "b"), fn(S{1, "<"}), fn(&S{1, "x"}), fn([]string{"a&", "b"}, Lv(1)), fn(nil), fn(Lv(2)), fn(errors.New("<e>")), fn())
	}
	for _, v := range []any{0, 1, "", "a", nil, []int{}, []int{1}, map[string]int{}, S{}, &S{}, (*S)(nil), false, 1.5, Lv(0), func() {}, make(chan int)} {
		tr, ok := template.IsTrue(v)
		t2, ok2 := ht.IsTrue(v)
		fmt.Print(tr, ok, t2, ok2, " ")
	}
	fmt.Println(ht.ErrBadHTML == 2, ht.OK, ht.ErrSlashAmbig)
	_, err = ht.Must(ht.New("x").Parse("<a href='{{if .}}\"{{end}}>")).Clone()
	err = ht.Must(ht.New("x").Parse("<a href='{{.}}")).Execute(io.Discard, 1)
	var he *ht.Error
	fmt.Println(errors.As(err, &he), he != nil && he.ErrorCode == ht.ErrEndContext, err)
	if he != nil {
		switch he.ErrorCode {
		case ht.ErrBadHTML:
			fmt.Println("bad")
		case ht.ErrEndContext:
			fmt.Println("end")
		}
		var c ht.ErrorCode = he.ErrorCode
		fmt.Printf("%T %v\n", c, c)
	}
	_, err = time.LoadLocationFromTZData("x", []byte("bad"))
	fmt.Println(err)
	ow := io.NewOffsetWriter(os.Stdout, 2)
	fmt.Println(ow != nil)
}
