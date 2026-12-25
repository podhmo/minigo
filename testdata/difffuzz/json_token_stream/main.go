// Decoder.Token yields json.Delim values, and the helpers around it match
// go: HTMLEscape, Encoder options and json.Number methods.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type item struct {
	ID int `json:"id"`
}

func walk(src string, num bool) {
	dec := json.NewDecoder(strings.NewReader(src))
	if num {
		dec.UseNumber()
	}
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Println("err", err)
			return
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			fmt.Printf("delim %s %v %c %d %q %T\n", t, t, t, depth, t.String(), t)
		case string:
			fmt.Printf("string %q\n", t)
		case float64:
			fmt.Println("float", t)
		case json.Number:
			i, err := t.Int64()
			fmt.Println("number", t, i, err)
		case bool:
			fmt.Println("bool", t)
		case nil:
			fmt.Println("null")
		default:
			fmt.Printf("other %T\n", t)
		}
	}
}

func expect(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != want {
		return fmt.Errorf("want %v, got %v", want, tok)
	}
	return nil
}

func main() {
	walk(`{"a":[1,2.5,"x",null,true],"b":{}}`, false)
	walk(`[1,2.5]`, true)
	walk(`[1,`, false)

	dec := json.NewDecoder(strings.NewReader(`[{"id":1},{"id":2}]`))
	fmt.Println(expect(dec, '['))
	for dec.More() {
		var it item
		fmt.Println(dec.Decode(&it), it, dec.InputOffset())
	}
	fmt.Println(expect(dec, ']'))
	fmt.Println(expect(json.NewDecoder(strings.NewReader(`{}`)), '['))
	fmt.Println(expect(json.NewDecoder(strings.NewReader(`"s"`)), '['))

	var tok json.Token = json.Delim('{')
	fmt.Println(tok == json.Delim('{'), tok)
	var d json.Delim
	fmt.Println(int(d), json.Delim(91), rune(json.Delim(']')))
	toks := []json.Token{json.Delim('['), "x", 1.5, nil}
	fmt.Println(toks, len(toks))
	seen := map[json.Delim]int{'{': 1}
	seen[json.Delim('{')]++
	fmt.Println(seen['{'])

	var buf bytes.Buffer
	json.HTMLEscape(&buf, []byte(`{"a":"<b>&\u2028"}`))
	fmt.Println(buf.String())
	buf.Reset()
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(">", " ")
	fmt.Println(enc.Encode(map[string]any{"h": "<&>", "l": []int{1}}))
	fmt.Print(buf.String())
	b, err := json.MarshalIndent([]any{1, map[string]int{}, []int{}}, "", "\t")
	fmt.Println(string(b), err)
	fmt.Println(json.Valid([]byte(`{"a":1}`)), json.Valid([]byte(`{a:1}`)))
	n := json.Number("12.5")
	f, err := n.Float64()
	fmt.Println(f, err, n.String())
	_, err = n.Int64()
	fmt.Println(err)
	rest, _ := io.ReadAll(json.NewDecoder(strings.NewReader("1 2")).Buffered())
	fmt.Println(len(rest))
	fields()
}

// fields writes to a buffer reached through a field, an element and a
// pointer to the struct.
func fields() {
	type out struct{ Buf bytes.Buffer }
	var s out
	p := &out{}
	bufs := make([]bytes.Buffer, 2)
	json.HTMLEscape(&s.Buf, []byte(`"<b>"`))
	json.HTMLEscape(&s.Buf, []byte(`"&"`))
	fmt.Println(s.Buf.String())
	fmt.Println(json.Compact(&p.Buf, []byte(`{ "a" : 1 }`)), json.Indent(&p.Buf, []byte(`[1]`), "", " "), p.Buf.String())
	json.HTMLEscape(&bufs[1], []byte(`">"`))
	fmt.Println(bufs[0].Len(), bufs[1].String())
}
