package main

import (
	"encoding"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

type Embedded struct {
	json.RawMessage
	N int
}

type EmbeddedPtr struct{ *json.RawMessage }

type Holder struct {
	P  json.RawMessage
	IP net.IP
}

func decode(u json.Unmarshaler, s string) error { return u.UnmarshalJSON([]byte(s)) }

func main() {
	// UnmarshalJSON has a pointer receiver: raw.UnmarshalJSON takes &raw
	// whatever was assigned to raw before
	var raw json.RawMessage
	fmt.Println(raw.UnmarshalJSON([]byte("[0]")), string(raw))
	raw = json.RawMessage("1")
	fmt.Println(raw.UnmarshalJSON([]byte("[2]")), string(raw))
	raw = append(raw, ' ')
	fmt.Println(raw.UnmarshalJSON([]byte("[3]")), string(raw))
	raw = raw[1:2]
	fmt.Println(raw.UnmarshalJSON([]byte("[4]")), string(raw))
	raw = nil
	fmt.Println(raw.UnmarshalJSON([]byte("[5]")), string(raw))
	local := json.RawMessage("x")
	func() { fmt.Println(local.UnmarshalJSON([]byte("[6]"))) }()
	fmt.Println(string(local))

	// a method value and a method expression bind the variable
	f := raw.UnmarshalJSON
	raw = json.RawMessage("1")
	fmt.Println(f([]byte("[7]")), string(raw))
	fmt.Println((*json.RawMessage).UnmarshalJSON(&raw, []byte("[8]")), string(raw))

	// only the pointer is a json.Unmarshaler
	fmt.Println(decode(&raw, "[9]"), string(raw))
	var v any = raw
	_, ok := v.(json.Unmarshaler)
	v = &raw
	_, okPtr := v.(json.Unmarshaler)
	fmt.Println(ok, okPtr)

	// fields, elements and embedded fields are addressable too
	h := Holder{P: json.RawMessage("1")}
	l := make([]json.RawMessage, 2)
	fmt.Println(h.P.UnmarshalJSON([]byte("[10]")), l[1].UnmarshalJSON([]byte("[11]")))
	fmt.Println(string(h.P), string(l[1]), l[0] == nil)
	var e Embedded
	fmt.Println(e.UnmarshalJSON([]byte("[12]")), string(e.RawMessage))
	fmt.Println(decode(&e, "[13]"), json.Unmarshal([]byte("[14]"), &e), string(e.RawMessage))
	var pointee json.RawMessage
	ep := EmbeddedPtr{&pointee}
	fmt.Println(ep.UnmarshalJSON([]byte("[15]")), string(pointee))

	// an interface variable decodes as an interface
	var a any = raw
	fmt.Println(json.Unmarshal([]byte(`"s"`), &a), a)

	// the other host values boxed by value work the same way
	fmt.Println(h.IP.UnmarshalText([]byte("1.2.3.4")), h.IP)
	ip := net.IP{1, 1, 1, 1}
	var tu encoding.TextUnmarshaler = &ip
	fmt.Println(tu.UnmarshalText([]byte("5.6.7.8")), ip)
	fmt.Println(ip.UnmarshalText([]byte("zz")), ip)
	var t time.Time
	fmt.Println(t.UnmarshalJSON([]byte(`"2020-01-02T03:04:05Z"`)), t)
}
