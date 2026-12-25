package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
)

type Envelope struct {
	Payload json.RawMessage `json:"payload"`
}

type Blob = []byte

type MyRaw json.RawMessage

func poke(raw json.RawMessage) { raw[0] = 'P' }

func result(b []byte) json.RawMessage { return b }

func plain(raw json.RawMessage) []byte { return raw }

func pair(b []byte) (net.IP, error) { return b, nil }

func id[T any](x T) T { return x }

func variadic(raws ...json.RawMessage) { raws[0][0] = 'V' }

func main() {
	// an unnamed []byte assigns to a named host slice and shares its array
	b := []byte("abcd")
	var raw json.RawMessage
	raw = b
	b[0] = 'X'
	raw[1] = 'Y'
	fmt.Println(string(raw), string(b))
	var dyn any = raw
	_, named := dyn.(json.RawMessage)
	_, unnamed := dyn.([]byte)
	fmt.Println(named, unnamed)

	// every assignment context
	poke(b)
	fmt.Println(string(b))
	result(b)[1] = 'R'
	fmt.Println(string(b))
	variadic(b)
	fmt.Println(string(b))
	ip, _ := pair(b)
	ip[3] = '4'
	fmt.Println(string(b), ip)
	env := Envelope{Payload: b}
	env.Payload[2] = 'E'
	env.Payload = b
	fmt.Println(string(b), string(env.Payload))
	list := []json.RawMessage{b}
	list = append(list, b)
	list[1][0] = 'L'
	m := map[string]json.RawMessage{"lit": b}
	m["set"] = b
	m["set"][1] = 'M'
	ch := make(chan json.RawMessage, 1)
	ch <- b
	(<-ch)[2] = 'C'
	func() { p := &raw; *p = b; (*p)[3] = 'D' }()
	fmt.Println(string(b), string(list[0]), string(m["lit"]), string(raw))
	var mine MyRaw = b
	mine[0] = 'm'
	var blob Blob = b
	raw = blob
	raw[1] = 'b'
	fmt.Printf("%s %T\n", b, mine)

	// the other direction shares too, and drops the name
	var back []byte = raw
	back[0] = '1'
	plain(raw)[1] = '2'
	fmt.Printf("%s %T %T\n", raw, back, plain(raw))
	back = net.IPv4(1, 2, 3, 4)
	fmt.Printf("%T %d\n", back, len(back))

	// length, capacity and append within capacity follow the array
	buf := make([]byte, 2, 8)
	raw = buf[:1]
	fmt.Println(len(raw), cap(raw))
	raw = append(raw, 7, 9)
	fmt.Println(buf, buf[:3])

	// tuple, range, copy and generic results
	var n int
	raw, n = []byte("tuple"), 1
	fmt.Println(string(raw), n)
	for _, raw = range [][]byte{[]byte("one"), []byte("two")} {
		fmt.Println(string(raw))
	}
	raw = make([]byte, 2)
	fmt.Println(copy(raw, "xyz"), string(raw))
	raw = id([]byte("generic"))
	fmt.Println(string(raw))

	// nil stays nil, empty stays non-nil
	var none []byte
	raw = none
	fmt.Println(raw == nil, len(raw))
	back = raw
	fmt.Println(back == nil)
	fmt.Println(json.RawMessage(nil) == nil, net.IP(nil) == nil, url.Values(nil) == nil)
	raw = []byte{}
	fmt.Println(raw == nil)

	// methods and host calls see the assigned bytes
	raw = []byte(`{"k":1}`)
	out, err := json.Marshal(Envelope{Payload: []byte(`[1, 2]`)})
	fmt.Println(string(out), err)
	fmt.Println(raw.UnmarshalJSON([]byte("true")), string(raw))
	var local net.IP = []byte{127, 0, 0, 1}
	fmt.Println(local, local.IsLoopback())
}
