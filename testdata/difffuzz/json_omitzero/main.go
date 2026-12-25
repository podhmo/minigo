// `,omitzero` drops a field whose IsZero method, or else its type's zero
// value, says it is zero.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

type Z struct{ N int }

func (z Z) IsZero() bool { return z.N == 7 }

type PZ struct{ N int }

func (z *PZ) IsZero() bool { return z.N == 7 }

type I interface{ IsZero() bool }
type T struct {
	S    []int              `json:"s,omitzero"`
	M    map[string]int     `json:"m,omitzero"`
	A    [2]int             `json:"a,omitzero"`
	St   struct{ X, Y int } `json:"st,omitzero"`
	Z    Z                  `json:"z,omitzero"`
	P    PZ                 `json:"p,omitzero"`
	PP   *PZ                `json:"pp,omitzero"`
	ZP   *Z                 `json:"zp,omitzero"`
	I    I                  `json:"i,omitzero"`
	An   any                `json:"an,omitzero"`
	T    time.Time          `json:"t,omitzero"`
	D    time.Duration      `json:"d,omitzero"`
	F    float64            `json:"f,omitzero,omitempty"`
	Str  string             `json:"str,omitzero"`
	B    bool               `json:"b,omitzero"`
	Both []int              `json:"both,omitempty,omitzero"`
	Fn   func()             `json:"fn,omitzero"`
	TP   *time.Time         `json:"tp,omitzero"`
}

// Embedded fields keep their own options.
type Base struct {
	ID int `json:"id,omitzero"`
}
type Outer struct {
	Base
	F float64 `json:",omitzero"`
}

func show(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
}

func main() {
	show(T{})
	show(&T{})
	show(T{S: []int{}, M: map[string]int{}, A: [2]int{0, 1}, St: struct{ X, Y int }{0, 2}, Z: Z{1}, P: PZ{1}, PP: &PZ{}, ZP: &Z{}, I: Z{1}, An: 0, T: time.Unix(1, 0).UTC(), D: 1, F: 1, Str: "x", B: true, Both: []int{}, TP: &time.Time{}})
	show(T{Z: Z{7}, P: PZ{7}, PP: &PZ{7}, ZP: &Z{7}, I: Z{7}, An: Z{7}, Both: []int{1}})
	show(&T{Z: Z{7}, P: PZ{7}, An: ""})
	show([]T{{P: PZ{7}}})
	show(Outer{})
	show(Outer{Base{1}, math.Copysign(0, -1)})
}
