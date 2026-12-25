package main

import (
	"encoding/json"
	"fmt"
	"slices"
)

func count(bs ...byte) int { return len(bs) }

func main() {
	// a declared RawMessage works with append, copy and spread
	var raw json.RawMessage
	fmt.Println(json.Unmarshal([]byte(`"banana"`), &raw))
	bs := make([]byte, 3)
	fmt.Println(copy(bs, raw), string(bs))
	fmt.Println(string(append([]byte("x"), raw...)), count(raw...))
	app := append(raw, '!')
	fmt.Println(string(app), string(raw))
	fmt.Println(copy(raw, "zz"), string(raw))

	// the results assign back and the variable decodes again
	raw = append(raw, ' ')
	fmt.Println(string(raw), len(raw))
	fmt.Println(json.Unmarshal([]byte(`[4]`), &raw), string(raw))
	raw = slices.Clone(raw)
	fmt.Println(json.Unmarshal([]byte(`[5, 6]`), &raw), string(raw), slices.Contains(raw, '6'))
	b, err := raw.MarshalJSON()
	fmt.Println(string(b), err)

	// a zero RawMessage is an empty slice
	var zero json.RawMessage
	fmt.Println(len(slices.Clone(zero)), slices.Equal(zero, nil), slices.Compare(zero, raw))
	slices.Sort(zero)
	slices.Reverse(zero)
	fmt.Println(copy(bs, zero), copy(zero, bs), count(zero...))
	fmt.Println(string(append(zero, '1')), len(zero), len(append([]byte(nil), zero...)))
	zero = append(zero, "[8]"...)
	var xs []int
	fmt.Println(json.Unmarshal(zero, &xs), xs)
}
