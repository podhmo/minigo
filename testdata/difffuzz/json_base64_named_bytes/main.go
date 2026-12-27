// encoding/json reads and writes base64 for []T with T = uint8 and for a
// declared byte type.
package main

import (
	"encoding/json"
	"fmt"
)

func set[T any](v ...T) {
	fmt.Println(json.Unmarshal([]byte(`"AID/"`), &v), v)
	p := &v
	fmt.Println(json.Unmarshal([]byte(`"AID/"`), p), v)
	fmt.Printf("%T\n", v)
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
	type S struct{ X []T }
	b, _ = json.Marshal(S{v})
	fmt.Println(string(b))
	var s S
	fmt.Println(json.Unmarshal(b, &s), s)
}

func main() {
	set[uint8](1)
	v := []uint8{1}
	fmt.Println(json.Unmarshal([]byte(`"AID/"`), &v), v)
	var w []byte
	fmt.Println(json.Unmarshal([]byte(`"AID/"`), &w), w)
}

type MB byte

func (m MB) String() string { return fmt.Sprint("mb", byte(m)) }

func init() {
	var m []MB
	fmt.Println(json.Unmarshal([]byte(`"AID/"`), &m), m, len(m))
	fmt.Printf("%T %v\n", m[0], m[1])
	set[MB](1)
}
