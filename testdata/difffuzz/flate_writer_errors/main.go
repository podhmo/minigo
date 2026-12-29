// compress/flate's writer and error types as a script sees them.
package main

import (
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

type counter struct {
	n    int
	fail error
	max  int
}

func (c *counter) Write(p []byte) (int, error) {
	if c.fail != nil && c.n+len(p) > c.max {
		return 0, c.fail
	}
	c.n += len(p)
	return len(p), nil
}

type wrapped struct {
	*flate.Writer
	name string
}

type panicking struct{}

func (panicking) Write([]byte) (int, error) { panic("write panics") }

func try(f func()) {
	defer func() { fmt.Println("recovered:", recover()) }()
	f()
}

type options struct {
	level int
	w     *flate.Writer
}

var pool = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
	return w
}}

func roundTrip(level int, s string) (string, error) {
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, level)
	if err != nil {
		return "", err
	}
	if _, err := w.Write([]byte(s)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	out, err := io.ReadAll(flate.NewReader(&buf))
	return string(out), err
}

func noise(n int) string {
	var sb strings.Builder
	x := uint32(1)
	for sb.Len() < n {
		x = x*1664525 + 1013904223
		sb.WriteByte(byte(x >> 24))
	}
	return sb.String()
}

func main() {
	fmt.Println(flate.NoCompression, flate.BestSpeed, flate.BestCompression, flate.DefaultCompression, flate.HuffmanOnly)
	var f8 int8 = flate.HuffmanOnly
	fmt.Println(f8)
	text := strings.Repeat("abcabcabd", 500) + noise(3000)
	for level := -3; level <= 10; level++ {
		s, err := roundTrip(level, text)
		fmt.Println(level, s == text, err)
	}
	w, err := flate.NewWriter(io.Discard, 42)
	fmt.Println(w == nil, err)
	fmt.Printf("%T\n", w)

	// Flush makes everything written so far readable.
	pr, pw := io.Pipe()
	lines := make(chan string, 3)
	go func() {
		r := flate.NewReader(pr)
		b := make([]byte, 5)
		for range 2 {
			_, err := io.ReadFull(r, b)
			lines <- fmt.Sprint(string(b), err)
		}
		n, err := r.Read(b)
		lines <- fmt.Sprint(n, err)
	}()
	fw, _ := flate.NewWriter(pw, flate.DefaultCompression)
	io.WriteString(fw, "hello")
	fmt.Println(fw.Flush(), <-lines)
	io.WriteString(fw, "world")
	fmt.Println(fw.Close(), <-lines, <-lines)

	// errors of the writer below
	mine := errors.New("disk full")
	c := &counter{fail: mine, max: 100}
	w, _ = flate.NewWriter(c, flate.NoCompression)
	_, err = w.Write([]byte(noise(100000)))
	fmt.Println(err, err == mine, c.n <= 100)
	err = w.Close()
	fmt.Println(err, err == mine)
	c = &counter{}
	w.Reset(c)
	n, err := w.Write([]byte("again"))
	fmt.Println(n, err, w.Close(), c.n > 0)
	_, err = w.Write([]byte("closed"))
	fmt.Println(err)

	// made over nil, as pools do
	w, err = flate.NewWriter(nil, 1)
	fmt.Println(w != nil, err)
	c = &counter{}
	w.Reset(c)
	fmt.Println(w.Close(), c.n > 0)
	var none io.Writer
	w, err = flate.NewWriter(none, 1)
	fmt.Println(w != nil, err)

	// a pool, embedding, fields
	pw2 := pool.Get().(*flate.Writer)
	c = &counter{}
	pw2.Reset(c)
	io.Copy(pw2, strings.NewReader(text))
	pw2.Close()
	pool.Put(pw2)
	fmt.Println(c.n > 0, c.n < len(text))
	x := wrapped{Writer: pw2, name: "x"}
	var buf bytes.Buffer
	x.Reset(&buf)
	fmt.Fprintf(x, "%d-%s", 1, x.name)
	x.Close()
	out, err := io.ReadAll(flate.NewReader(&buf))
	fmt.Println(string(out), err)
	o := options{level: 3}
	fmt.Println(o.w == nil)
	o.w, _ = flate.NewWriter(io.Discard, o.level)
	fmt.Println(o.w != nil)
	var wc io.WriteCloser = o.w
	_, isFlusher := wc.(interface{ Flush() error })
	_, isWriter := wc.(*flate.Writer)
	fmt.Println(isFlusher, isWriter)
	fmt.Printf("%T %T\n", wc, flate.NewReader(&buf))

	try(func() {
		w, _ := flate.NewWriter(panicking{}, 1)
		w.Close()
	})
	try(func() {
		w := new(flate.Writer)
		w.Close()
	})

	// the errors for bad input
	_, err = io.ReadAll(flate.NewReader(strings.NewReader("\xff\xff\xff")))
	fmt.Println(err)
	var ce flate.CorruptInputError
	fmt.Println(errors.As(err, &ce), int64(ce))
	v, ok := err.(flate.CorruptInputError)
	fmt.Printf("%T %v %d\n", err, ok, v)
	switch e := err.(type) {
	case flate.InternalError:
		fmt.Println("internal", e)
	case flate.CorruptInputError:
		fmt.Println("corrupt", int64(e), e == flate.CorruptInputError(int64(e)))
	}
	fmt.Println(flate.CorruptInputError(7).Error(), flate.InternalError("x").Error())
	err = fmt.Errorf("wrap: %w", flate.CorruptInputError(9))
	fmt.Println(errors.As(err, &ce), ce, errors.Is(err, flate.CorruptInputError(9)))
	re := &flate.ReadError{Offset: 3, Err: io.EOF}
	we := &flate.WriteError{Offset: 4, Err: io.EOF}
	fmt.Println(re, we, re.Err == io.EOF)
	_, err = io.ReadAll(flate.NewReader(strings.NewReader("")))
	fmt.Println(err == io.ErrUnexpectedEOF)
	var _ flate.Reader = bytes.NewReader(nil)
	var ir io.Reader = bytes.NewReader(nil)
	_, isR := ir.(flate.Reader)
	_, isR2 := io.LimitReader(ir, 1).(flate.Reader)
	_, isRes := flate.NewReader(ir).(flate.Resetter)
	fmt.Println(isR, isR2, isRes)
}
