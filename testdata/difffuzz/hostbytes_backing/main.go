package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// share assigns b to a net.IP and reports whether writes on either side
// reach the other.
func share(name string, b []byte) {
	var ip net.IP = b
	b[0] = 90
	ip[1] = 91
	fmt.Println(name, ip[0], b[1])
}

type Holder struct {
	Arr   [4]byte
	Bytes []byte
}

func main() {
	// every way to build a []byte yields an array a host slice can share
	var arr [4]byte
	share("array", arr[:])
	fmt.Println(arr)
	var h Holder
	share("field array", h.Arr[:])
	cp := h.Arr
	cp[0] = 1
	fmt.Println(h.Arr, cp, h.Arr == cp, h.Arr == [4]byte{90, 91})
	p := new([4]byte)
	share("new array", p[:])
	fmt.Println(*p)
	grid := [2][4]byte{}
	share("nested array", grid[1][:])
	fmt.Println(grid)

	share("literal", []byte{1, 2, 3, 4})
	share("make", make([]byte, 4))
	share("append", append([]byte(nil), 1, 2, 3, 4))
	share("append rune", utf8.AppendRune([]byte("a"), 'é'))
	share("upper", []byte(strings.ToUpper("abcd")))
	share("bytes.Repeat", bytes.Repeat([]byte{1}, 4))
	share("slices.Repeat", slices.Repeat([]byte{1}, 4))
	share("slices.Concat", slices.Concat([]byte{1, 2}, []byte{3, 4}))
	share("slices.Collect", slices.Collect(slices.Values([]byte{1, 2, 3, 4})))
	share("slices.Sorted", slices.Sorted(slices.Values([]byte{4, 2, 3, 1})))
	share("slices.Clone", slices.Clone([]byte{1, 2, 3, 4}))
	share("reflect", reflect.MakeSlice(reflect.TypeOf([]byte{}), 4, 8).Interface().([]byte))

	fmt.Println(json.Unmarshal([]byte(`{"Bytes":"AQIDBA==","Arr":[1,2,3]}`), &h))
	share("json base64", h.Bytes)
	share("json array", h.Arr[:])
	fmt.Println(h)

	var buf bytes.Buffer
	buf.WriteString("abcd")
	share("buffer", buf.Bytes())
	fmt.Println(buf.String())

	// the explicit conversion shares the same way
	b := h.Arr[:]
	raw := json.RawMessage(b)
	raw[2] = 'z'
	fmt.Println(h.Arr)
}
