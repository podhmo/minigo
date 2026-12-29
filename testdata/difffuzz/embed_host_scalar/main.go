package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"syscall"
	"time"
)

// A struct with an embedded time.Duration, time.Month, syscall.Errno or another
// named number of the standard library has its methods.

type Du struct{ time.Duration }

func (d Du) MarshalText() ([]byte, error) { return []byte(d.String()), nil }
func (d *Du) UnmarshalText(b []byte) (err error) {
	d.Duration, err = time.ParseDuration(string(b))
	return
}

type Pl struct{ time.Duration }
type PP struct{ *time.Duration }
type N struct {
	Pl
	X int
}
type Al = time.Duration
type A struct{ Al }
type E struct{ syscall.Errno }
type W struct {
	time.Weekday
	name string
}
type G[T any] struct {
	time.Month
	v T
}

type Tw struct {
	time.Duration
	time.Month
}

func main() {
	b, err := json.Marshal(map[string]any{"t": Du{time.Minute}})
	fmt.Println(string(b), err)
	var c struct{ T Du }
	fmt.Println(json.Unmarshal([]byte(`{"T":"1h2m"}`), &c), c.T, c.T.Minutes(), c)
	p := Pl{3 * time.Second}
	fmt.Println(p, &p, []Pl{p}, N{p, 1}, N{p, 1}.Seconds())
	fmt.Printf("%v %+v %s %d %T\n", p, p, p, p, p)
	var s fmt.Stringer = p
	fmt.Println(s.String())
	s = &p
	p.Duration *= 2
	fmt.Println(s.String(), p.Round(4*time.Second), p.Truncate(4*time.Second))
	d := time.Hour
	pp := PP{&d}
	d++
	fmt.Println(pp.Hours() > 1, pp.String())
	fmt.Println(A{4}.String(), A{4})
	var e error = E{syscall.ENOENT}
	fmt.Println(e, e.(E).Is(os.ErrNotExist), e.(E).Temporary())
	fmt.Println(W{time.Friday, "f"}, W{time.Friday, "f"}.String(), G[int]{time.May, 2}.String())
	fmt.Println(Tw{1, 2}.Hours() > 0)
	t := reflect.TypeOf(p)
	fmt.Println(t.NumMethod(), reflect.TypeOf(&p).NumMethod())
	for i := range t.NumMethod() {
		fmt.Println(t.Method(i).Name, t.Method(i).Type)
	}
	fmt.Println(reflect.ValueOf(p).MethodByName("Seconds").Call(nil)[0])
	g := p.Seconds
	h := (*Pl).String
	i := interface{ Seconds() float64 }(p)
	fmt.Println(g(), h(&p), Pl.Minutes(p), i.Seconds())
	_, ok := any(Tw{1, 2}).(fmt.Stringer)
	fmt.Println(ok)
	switch x := any(p).(type) {
	case error:
		fmt.Println("error")
	case fmt.Stringer:
		fmt.Println("stringer", x)
	}
}
