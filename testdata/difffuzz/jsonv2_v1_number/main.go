package main

import (
	v1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
)

// msg is err's text. v2 picks "cannot" or "unable to" at random, once per
// process.
func msg(err error) string {
	return strings.ReplaceAll(fmt.Sprint(err), "unable to", "cannot")
}

type doc struct {
	N  v1.Number            `json:"n"`
	P  *v1.Number           `json:"p"`
	Z  v1.Number            `json:"z,omitzero"`
	S  v1.Number            `json:"s,string"`
	L  []v1.Number          `json:"l"`
	M  map[string]v1.Number `json:"m"`
	A  any                  `json:"a"`
	KM map[v1.Number]int    `json:"km"`
}

func show(v any, opts ...json.Options) {
	b, err := json.Marshal(v, opts...)
	fmt.Println(string(b), msg(err))
}

func read(src string, opts ...json.Options) {
	var d doc
	err := json.Unmarshal([]byte(src), &d, opts...)
	p := "nil"
	if d.P != nil {
		p = d.P.String()
	}
	fmt.Println(d.N, p, d.S, d.L, d.M, d.A, d.KM, msg(err))
	if err == nil && d.N != "" {
		f, err := d.N.Float64()
		fmt.Printf("%v %v %T %v\n", f, err, d.N, any(d.N) == any(v1.Number(string(d.N))))
	}
}

// json.Number is a JSON number under encoding/json/v2 too.
func main() {
	n := v1.Number("12.50")
	d := doc{N: n, P: &n, S: "7", L: []v1.Number{"1", ""}, M: map[string]v1.Number{"k": "1e3"}, A: n, KM: map[v1.Number]int{"5": 1}}
	src := `{"n":3.10,"p":4,"s":"5","l":[1,-2.0],"m":{"k":1e3},"a":6,"km":{"8":9}}`
	for _, opts := range [][]json.Options{nil, {v1.DefaultOptionsV1()}, {json.StringifyNumbers(true)}} {
		show(n, opts...)
		show(&n, opts...)
		show(d, opts...)
		show(v1.Number("bad"), opts...)
		read(src, opts...)
		read(`{"n":"3"}`, opts...)
		read(`{"n":"x"}`, opts...)
		read(`{"n":null}`, opts...)
		read(`{"n":true}`, opts...)
	}

	fmt.Println(json.Unmarshal([]byte(`3.10`), &n), n)
	t := reflect.TypeFor[v1.Number]()
	mt, ut := reflect.TypeFor[json.MarshalerTo](), reflect.TypeFor[json.UnmarshalerFrom]()
	fmt.Println(t.Implements(mt), reflect.PointerTo(t).Implements(mt), t.Implements(ut), reflect.PointerTo(t).Implements(ut))
	var sb strings.Builder
	enc := jsontext.NewEncoder(&sb)
	fmt.Println(n.MarshalJSONTo(enc), n.MarshalJSONTo(enc), sb.String())
	fmt.Println(n.UnmarshalJSONFrom(jsontext.NewDecoder(strings.NewReader("42"))), n)

	// the host-bound side of encoding/json keeps working next to them.
	b, err := v1.Marshal(d)
	fmt.Println(string(b), err)
	var back doc
	fmt.Println(v1.Unmarshal(b, &back), back.N, back.L)
}
