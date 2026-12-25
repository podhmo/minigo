// The Type of a json error is a reflect.Type: it describes the script type
// and equals what reflect.TypeOf answers.
package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

type In struct{ B int }
type MyI int
type Rec struct {
	I  int
	S  []string
	In In
	M  map[string]int
	P  *In
	A  [2]int
	T  time.Duration
	My MyI
	F  func()
	St fmt.Stringer
}

func desc(t reflect.Type) string {
	if t == nil {
		return "nil"
	}
	s := fmt.Sprintf("%v name=%q pkg=%q kind=%v", t, t.Name(), t.PkgPath(), t.Kind())
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		s += " elem=(" + desc(t.Elem()) + ")"
	case reflect.Struct:
		s += fmt.Sprint(" nf=", t.NumField(), " ", t.Field(0).Name)
	}
	return s
}
func main() {
	for _, s := range []string{`{"I":"x"}`, `{"S":1}`, `{"In":1}`, `{"M":1}`, `{"P":1}`, `{"A":1}`, `{"T":"x"}`, `{"My":"x"}`, `{"F":1}`, `{"St":1}`} {
		var r Rec
		err := json.Unmarshal([]byte(s), &r)
		t := err.(*json.UnmarshalTypeError)
		fmt.Println(desc(t.Type), t.Type == reflect.TypeOf(0), t.Type == reflect.TypeOf(MyI(0)), t.Type == reflect.TypeFor[In]())
	}
	for _, x := range []any{(*In)(nil), 3, In{}, (**int)(nil), map[string]int{}} {
		err := json.Unmarshal([]byte("1"), x)
		fmt.Println(desc(err.(*json.InvalidUnmarshalError).Type))
	}
	fmt.Println(json.NewDecoder(strings.NewReader("1")).Decode(nil).(*json.InvalidUnmarshalError).Type == nil)
	for _, x := range []any{func() {}, make(chan In), struct{ F func(int) In }{}, []chan<- int{nil}} {
		_, err := json.Marshal(x)
		t := err.(*json.UnsupportedTypeError).Type
		fmt.Println(desc(t))
		if t.Kind() == reflect.Func {
			fmt.Println(t.NumIn(), t.NumOut())
		} else {
			fmt.Println(t.Elem(), t.ChanDir())
		}
	}
	_, err := json.Marshal(bad{})
	fmt.Println(desc(err.(*json.MarshalerError).Type))
}

type bad struct{ X int }

func (bad) MarshalJSON() ([]byte, error) { return nil, fmt.Errorf("x") }
