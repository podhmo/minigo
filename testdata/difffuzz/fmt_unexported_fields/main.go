// fmt calls no method of a value in an unexported field: host types.
package main

import (
	"fmt"
	"math/big"
	"net/netip"
	"net/url"
	"time"
)

type T struct {
	at time.Time
	At time.Time
	d  time.Duration
	D  time.Duration
	p  netip.Addr
	P  netip.Addr
	w  time.Weekday
	b  *big.Int
	m  map[string]time.Duration
	e  error
	s  []time.Duration
	u  url.URL
}

func main() {
	t := T{d: 1, D: 1, w: 2, P: netip.MustParseAddr("1.2.3.4"), m: map[string]time.Duration{"a": 1}, s: []time.Duration{1}}
	fmt.Printf("%v\n%+v\n", t, t)
	fmt.Printf("%#v\n", struct{ at time.Time }{})
	fmt.Printf("%#v\n", struct{ At time.Time }{})
	fmt.Printf("%#v\n", struct{ at []time.Time }{[]time.Time{{}}})
	fmt.Printf("%#v\n", struct {
		d time.Duration
		w time.Weekday
	}{1, 2})
	fmt.Printf("%#v\n", struct{ at struct{ T time.Time } }{})
	fmt.Printf("%v %+v\n", struct{ at time.Time }{time.Unix(0, 0).UTC()}, struct{ at time.Time }{time.Unix(0, 0).UTC()})
}
