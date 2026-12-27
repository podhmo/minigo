// text/template prints script values with String and Error methods as fmt does,
// at any depth.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"text/template"
	"time"
)

type au struct{ name string }

func (a au) String() string { return a.name + " (s)" }

type au2 struct{ Name string }

func (a au2) String() string { return a.Name + " (s)" }

type au3 struct{ Name string }

func (a au3) Error() string { return a.Name + " (e)" }

type base[T any] struct{ p *T }

type tv[T any] struct{ v *T }

func (t *tv[T]) Get() any { return *t.v }

type Ptr[T any] struct{ value T }

func (p *Ptr[T]) Get() any { return p.value }

func flagTypeTest[T, C any, V VC[T, C]](b FB[T, C, V], x T) { fmt.Printf("%T\n", b) }

type VC[T, C any] interface{ Create(T, *T, C) string }
type FB[T, C any, V VC[T, C]] struct {
	Val T
	Cfg C
	v   V
}
type TC struct{ L []string }
type TV struct{ t *time.Time }

func (TV) Create(a time.Time, b *time.Time, c TC) string { return "" }

type TF = FB[time.Time, TC, TV]

func main() {
	t := template.Must(template.New("").Parse("{{range .A}}{{.}}|{{end}}\n"))
	t.Execute(os.Stdout, map[string]any{"A": []any{au{"x"}, au2{"y"}, au3{"z"}, &au{"p"}, nil, "s"}})
	var d struct{ A []any }
	d.A = []any{au{"x"}, au2{"y"}, au3{"z"}, &au{"p"}, nil, "s"}
	t.Execute(os.Stdout, &d)

	var u []uint8
	dst := &u
	if q, ok := any(dst).(*[]uint8); ok {
		fmt.Println(json.Unmarshal([]byte(`"AID/"`), q), u)
	}
	fmt.Println(json.Unmarshal([]byte(`[1,2]`), &u), u)

	tm := time.Date(2025, 1, 2, 3, 4, 5, 6, time.UTC)
	p := &tm
	g := &Ptr[*time.Time]{value: p}
	r := g.Get()
	fmt.Println(r == any(p), r.(*time.Time) == p)
	flagTypeTest(TF{}, tm)
	flagTypeTest(FB[time.Time, TC, TV]{}, tm)
}
