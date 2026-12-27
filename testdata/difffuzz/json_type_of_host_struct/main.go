// type T time.Time encodes by its exported fields.
package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"time"
)

type MyT time.Time
type MU url.URL
type MA netip.Addr
type D time.Duration
type W struct {
	T MyT
	P *MyT
	L []MyT
	M map[string]MyT
	A any
	U MU
	D D
	E MyT `json:",omitempty"`
}
type OK time.Time

func (o OK) MarshalJSON() ([]byte, error) { return json.Marshal(time.Time(o)) }
func main() {
	x := MyT(time.Unix(5, 0).UTC())
	for _, v := range []any{x, &x, MyT{}, MU{Host: "a"}, W{T: x, P: &x, L: []MyT{x}, M: map[string]MyT{"a": x}, A: x, U: MU{Host: "h"}, D: 3}, OK(time.Unix(5, 0).UTC()), []OK{OK{}}, MA{}} {
		b, err := json.Marshal(v)
		fmt.Println(string(b), err)
	}
}
