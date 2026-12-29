package main

import (
	"encoding/json"
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/json_marshaler_imported_alias/p"
)

type T struct{ X int }

func (t *T) UnmarshalJSON(b p.Bytes) p.Err { t.X = len(b); return nil }

type M int

func (M) MarshalJSON() (p.B2, p.Err) { return []byte(`7`), nil }

type K struct{ X string }

func (k *K) UnmarshalText(b p.B2) p.Err   { k.X = "k" + string(b); return nil }
func (k K) MarshalText() (p.Bytes, error) { return []byte("t" + k.X), nil }

type N struct{ X int }

func (t *N) UnmarshalJSON(b p.Mine) error         { t.X = -1; return nil }
func (t N) MarshalJSON() (json.RawMessage, error) { return []byte(`8`), nil }

type E struct{ *T }
type byt = byte
type L struct{ X int }

func (t *L) UnmarshalJSON(b []byt) (err error) { t.X = 5; return }

type G[V any] struct{ X V }

func (g *G[V]) UnmarshalJSON(b []byte) error { var v V; g.X = v; return nil }

func main() {
	var t T
	err := json.Unmarshal([]byte(`{"X":99}`), &t)
	fmt.Println(err, t)
	b, err := json.Marshal([]any{M(0), K{"a"}, N{1}, map[K]int{{"q"}: 1}})
	fmt.Println(string(b), err)
	var k K
	fmt.Println(json.Unmarshal([]byte(`"z"`), &k), k)
	m := map[K]T{}
	fmt.Println(json.Unmarshal([]byte(`{"a":{"X":1}}`), &m), m)
	var n N
	fmt.Println(json.Unmarshal([]byte(`{"X":3}`), &n), n)
	e := E{&T{}}
	fmt.Println(json.Unmarshal([]byte(`{"X":3}`), &e), e.T.X)
	var l L
	fmt.Println(json.Unmarshal([]byte(`{"X":3}`), &l), l)
	g := G[int]{4}
	fmt.Println(json.Unmarshal([]byte(`{"X":3}`), &g), g)
	var s struct {
		A []T
		P *K
		N *N
	}
	fmt.Println(json.Unmarshal([]byte(`{"A":[{"X":1}],"P":"q","N":{"X":2}}`), &s), s.A, *s.P, *s.N)
}
