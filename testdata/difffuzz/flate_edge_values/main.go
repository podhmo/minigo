// Values at the edge of what compress/flate accepts from a script: a
// ReadByte of another shape, typed nils and a dictionary of a host type.
package main

import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"fmt"
	"io"
)

type otherByte struct{ data *bytes.Reader }

func (o otherByte) Read(p []byte) (int, error) { return o.data.Read(p) }
func (o otherByte) ReadByte() byte             { return 0xff }

type optional struct{ w io.Writer }

func (o *optional) Write(p []byte) (int, error) {
	if o == nil {
		return len(p), nil
	}
	return o.w.Write(p)
}

type empty struct{}

func (e *empty) Read(p []byte) (int, error) {
	if e == nil {
		return 0, io.EOF
	}
	return 0, io.ErrNoProgress
}

func main() {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, 9)
	w.Write([]byte("by Read"))
	w.Close()
	r := flate.NewReader(otherByte{bytes.NewReader(buf.Bytes())})
	out, err := io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)
	r.(flate.Resetter).Reset(otherByte{bytes.NewReader(buf.Bytes())}, nil)
	out, err = io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)

	var dst *optional
	w, err = flate.NewWriter(dst, 1)
	fmt.Println(err)
	w.Write([]byte("discarded"))
	fmt.Println(w.Close())
	var src *empty
	_, err = io.ReadAll(flate.NewReader(src))
	fmt.Println(err)

	var dict json.RawMessage
	fmt.Println(json.Unmarshal([]byte(`"a dictionary from json"`), &dict))
	buf.Reset()
	w, _ = flate.NewWriterDict(&buf, 9, dict)
	w.Write([]byte("a dictionary from json, twice"))
	w.Close()
	data := bytes.Clone(buf.Bytes())
	r = flate.NewReaderDict(bytes.NewReader(data), dict)
	out, err = io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)
	fmt.Println(r.(flate.Resetter).Reset(bytes.NewReader(data), dict))
	out, err = io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)
}
