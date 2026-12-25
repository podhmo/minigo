// Decode errors are encoding/json's own types, with Go's Type, Offset,
// Struct and Field, for script targets too.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type In struct{ B int }
type Rec struct {
	ID   int            `json:"id"`
	Tags []string       `json:"tags"`
	In   In             `json:"in"`
	Ins  []In           `json:"ins"`
	M    map[string]int `json:"m"`
	P    *In            `json:"p"`
	Arr  [2]int         `json:"arr"`
	T    time.Time
	U8   uint8
	F    float32
	N    json.Number
	By   []byte
	St   fmt.Stringer
}
type MyI int

func te(err error) {
	fmt.Println(err)
	var t *json.UnmarshalTypeError
	if errors.As(err, &t) {
		fmt.Printf("  type: %q %v off=%d struct=%q field=%q unwrap=%v\n", t.Value, t.Type, t.Offset, t.Struct, t.Field, t.Unwrap())
	}
	if t2, ok := err.(*json.UnmarshalTypeError); ok {
		fmt.Println("  assert", t2.Field)
	}
	var s *json.SyntaxError
	if errors.As(err, &s) {
		fmt.Println("  syntax", s.Offset)
	}
	var iv *json.InvalidUnmarshalError
	if errors.As(err, &iv) {
		fmt.Println("  invalid", iv.Type)
	}
	var pe *time.ParseError
	fmt.Println("  parse", errors.As(err, &pe))
}

func rec(s string) {
	var r Rec
	te(json.Unmarshal([]byte(s), &r))
}

func main() {
	rec(`{"id":"x"}`)
	rec(`{ "id" :  1.5 , "in":{"B":true}}`)
	rec(`{"in":{"B":true}}`)
	rec(`{"tags":[1,"a"]}`)
	rec(`{"tags":{"a":1}}`)
	rec(`{"ins":[{"B":1},{"B":"no"}]}`)
	rec(`{"m":{"k":"v"}}`)
	rec(`{"p":{"B":[1]}}`)
	rec(`{"arr":[1,"b"]}`)
	rec(`{"T":"bad"}`)
	rec(`{"U8":300}`)
	rec(`{"F":1e40}`)
	rec(`{"N":"abc"}`)
	rec(`{"N":true}`)
	rec(`{"By":"!!"}`)
	rec(`{"By":3}`)
	rec(`{"St":"x"}`)
	rec(`[1]`)
	rec(`"abc"`)
	rec(`{"id":1`)
	rec(``)
	rec(`{"id":1}x`)
	var i int
	te(json.Unmarshal([]byte(` "x"`), &i))
	var m MyI
	te(json.Unmarshal([]byte(`1.5`), &m))
	var mm map[int]bool
	te(json.Unmarshal([]byte(`{"a":true}`), &mm))
	te(json.Unmarshal([]byte(`{"1":3}`), &mm))
	var a struct{ X []int }
	te(json.Unmarshal([]byte(`{"X":[1,2,"q"]}`), &a))
	var rs []Rec
	te(json.Unmarshal([]byte(`[{"id":1},{"id":"b"}]`), &rs))
	d := json.NewDecoder(strings.NewReader(`{"id":1} {"id":"zz"} {"id":2,"q":1}`))
	var r Rec
	te(d.Decode(&r))
	te(d.Decode(&r))
	d.DisallowUnknownFields()
	te(d.Decode(&r))
	te(d.Decode(&r))

	te(json.Unmarshal([]byte(`1`), nil))
	te(json.Unmarshal([]byte(`1`), r))
	te(json.Unmarshal([]byte(`1`), 3))
	te(json.Unmarshal([]byte(`1`), (*Rec)(nil)))
	te(json.Unmarshal([]byte(`{bad`), (*int)(nil)))
	te(json.Unmarshal([]byte(`1`), map[string]int{}))
	te(json.NewDecoder(strings.NewReader("1")).Decode(nil))
	te(json.NewDecoder(strings.NewReader("1")).Decode(r))
}
