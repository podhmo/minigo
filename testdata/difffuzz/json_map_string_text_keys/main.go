// json names a member after a string-kinded map key itself, whatever its
// MarshalText says, also behind a pointer or in an interface. Other kinds
// use their MarshalText, keys that share a name all appear, and a key read back goes through UnmarshalText.
package main

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
)

type TK string

func (t TK) MarshalText() ([]byte, error) { return []byte("T-" + string(t)), nil }

func (t *TK) UnmarshalText(b []byte) error {
	*t = TK("U-" + string(b))
	return nil
}

type Derived TK

type Alias = TK

type Bad string

func (Bad) MarshalText() ([]byte, error) { return nil, errors.New("not called") }

type Ptr string

func (p *Ptr) MarshalText() ([]byte, error) { return []byte("P-" + string(*p)), nil }

type N int

func (n N) MarshalText() ([]byte, error) { return []byte(fmt.Sprint("N-", int(n))), nil }

// Same names every key alike: each key still writes its own member.
type Same int

func (Same) MarshalText() ([]byte, error) { return []byte("s"), nil }

type St struct{ A, B string }

func (s St) MarshalText() ([]byte, error) { return []byte(s.A + "/" + s.B), nil }

type Gen[K comparable] struct {
	M map[K]int `json:"m"`
}

type Embeds struct {
	Bad map[Bad]TK
	In  map[string]map[TK][]TK
}

func show(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
}

func main() {
	show(map[TK]int{"b": 1, "a": 2})
	show(map[Derived]int{"a": 1})
	show(map[Alias]TK{"a": "v"})
	show(map[Bad]int{"x": 1, "": 2})
	show(map[Ptr]int{"p": 1})
	show(map[N]int{3: 1, 20: 2})
	show(map[St]int{{"x", "y"}: 1})
	show(Gen[TK]{map[TK]int{"g": 1}})
	show(Embeds{map[Bad]TK{"b": "t"}, map[string]map[TK][]TK{"o": {"k": {"e"}}}})

	k, p := TK("k"), Ptr("q")
	show(map[*TK]int{&k: 1})
	show(map[*Ptr]int{&p: 1})
	show(map[encoding.TextMarshaler]int{k: 1, N(4): 2})
	show(map[encoding.TextMarshaler]int{&k: 1})
	show(map[interface {
		MarshalText() ([]byte, error)
	}]int{k: 1})

	pk := &k
	show(map[**TK]int{&pk: 1})
	show(map[*TK]int{nil: 1})
	s := St{"x", "y"}
	show(map[*St]int{&s: 1})
	n := N(5)
	show(map[*N]int{&n: 1})

	show(map[Same]int{1: 5, 2: 5, 3: 5})
	show(map[encoding.TextMarshaler]any{TK("N-4"): "v", N(4): "v", N(1): 1, N(9): 9})
	show(map[string]any{"z": map[Same][]int{1: {5}, 2: {5}}, "a": nil})

	var any1 any = map[TK]any{"a": map[Bad]int{"b": 1}}
	show(any1)
	b, err := json.MarshalIndent(map[TK]int{"z": 1, "<": 2}, "", " ")
	fmt.Println(string(b), err)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	fmt.Println(enc.Encode(map[TK]int{"<a>": 1}), buf.String())

	var m map[TK]int
	err = json.Unmarshal([]byte(`{"a":1}`), &m)
	fmt.Println(m, err)
	show(m)
}
