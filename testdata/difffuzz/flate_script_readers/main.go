// Readers written in the script under compress/flate, gzip and zlib:
// nothing after the compressed data may be read when the reader has
// ReadByte, and Reset must keep that.
package main

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strings"
)

type plain struct {
	data  []byte
	reads int
}

func (p *plain) Read(b []byte) (int, error) {
	p.reads++
	if len(p.data) == 0 {
		return 0, io.EOF
	}
	n := copy(b, p.data)
	p.data = p.data[n:]
	return n, nil
}

type byByte struct {
	plain
	bytes int
}

func (p *byByte) ReadByte() (byte, error) {
	p.bytes++
	if len(p.data) == 0 {
		return 0, io.EOF
	}
	c := p.data[0]
	p.data = p.data[1:]
	return c, nil
}

type embedded struct{ *bufio.Reader }

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

type panicking struct{}

func (panicking) Read([]byte) (int, error) { panic("read panics") }

func deflate(s string, dict []byte) []byte {
	var buf bytes.Buffer
	w, err := flate.NewWriterDict(&buf, flate.BestCompression, dict)
	if err != nil {
		panic(err)
	}
	io.WriteString(w, s)
	w.Close()
	return buf.Bytes()
}

func main() {
	text := strings.Repeat("hello, flate. ", 200)
	raw := append(deflate(text, nil), "TRAILER"...)

	p := &plain{data: bytes.Clone(raw)}
	out, err := io.ReadAll(flate.NewReader(p))
	fmt.Println(string(out) == text, err, len(p.data), p.reads)

	b := &byByte{plain: plain{data: bytes.Clone(raw)}}
	r := flate.NewReader(b)
	out, err = io.ReadAll(r)
	fmt.Println(string(out) == text, err, string(b.data), b.reads, b.bytes > 0, r.Close())

	e := embedded{bufio.NewReader(bytes.NewReader(raw))}
	out, err = io.ReadAll(flate.NewReader(e))
	rest, _ := io.ReadAll(e)
	fmt.Println(string(out) == text, err, string(rest))

	// the same through Reset
	p = &plain{data: bytes.Clone(raw)}
	fmt.Println(r.(flate.Resetter).Reset(p, nil))
	out, err = io.ReadAll(r)
	fmt.Println(string(out) == text, err, len(p.data), p.reads)
	b = &byByte{plain: plain{data: bytes.Clone(raw)}}
	fmt.Println(r.(flate.Resetter).Reset(b, nil))
	out, err = io.ReadAll(r)
	fmt.Println(string(out) == text, err, string(b.data), b.reads)

	// a dictionary, by the constructor and by Reset
	dict := []byte("hello, flate. ")
	small := deflate("hello, flate. hello!", dict)
	r = flate.NewReaderDict(&plain{data: bytes.Clone(small)}, dict)
	out, err = io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)
	r.(flate.Resetter).Reset(&byByte{plain: plain{data: bytes.Clone(small)}}, dict)
	out, err = io.ReadAll(r)
	fmt.Printf("%q %v\n", out, err)

	// two gzip members, then a zlib stream with a dictionary
	var gz bytes.Buffer
	for _, s := range []string{"first ", "second"} {
		w := gzip.NewWriter(&gz)
		w.Name = s
		w.Write([]byte(s))
		w.Close()
	}
	gr, err := gzip.NewReader(&plain{data: bytes.Clone(gz.Bytes())})
	fmt.Println(gr.Name, err)
	out, err = io.ReadAll(gr)
	fmt.Printf("%q %v\n", out, err)
	b = &byByte{plain: plain{data: append(bytes.Clone(gz.Bytes()), "rest"...)}}
	gr.Reset(b)
	gr.Multistream(false)
	out, err = io.ReadAll(gr)
	fmt.Printf("%q %v\n", out, err)
	fmt.Println(gr.Reset(b), gr.Name)
	gr.Multistream(false)
	out, err = io.ReadAll(gr)
	fmt.Printf("%q %v %q\n", out, err, b.data)

	var zb bytes.Buffer
	zw, _ := zlib.NewWriterLevelDict(&zb, 9, dict)
	zw.Write([]byte("hello, flate. zlib"))
	zw.Close()
	b = &byByte{plain: plain{data: append(zb.Bytes(), "rest"...)}}
	zr, err := zlib.NewReaderDict(b, dict)
	fmt.Println(err)
	out, err = io.ReadAll(zr)
	fmt.Printf("%q %v %q\n", out, err, b.data)

	r = flate.NewReader(nil)
	r.(flate.Resetter).Reset(&plain{data: bytes.Clone(raw)}, nil)
	out, err = io.ReadAll(r)
	fmt.Println(string(out) == text, err)

	// made here, read in a goroutine while this one goes on
	r = flate.NewReader(&byByte{plain: plain{data: bytes.Clone(raw)}})
	ch := make(chan int)
	go func() {
		out, _ := io.ReadAll(r)
		ch <- len(out)
	}()
	sum := 0
	for i := range 20000 {
		sum += i
	}
	fmt.Println(sum, <-ch)

	// errors and panics of the reader
	mine := errors.New("mine")
	_, err = io.ReadAll(flate.NewReader(failing{mine}))
	fmt.Println(err, err == mine)
	_, err = io.ReadAll(flate.NewReader(failing{io.EOF}))
	fmt.Println(err, err == io.ErrUnexpectedEOF)
	defer func() { fmt.Println("recovered:", recover()) }()
	io.ReadAll(flate.NewReader(panicking{}))
}
