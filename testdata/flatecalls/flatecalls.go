// Package flatecalls keeps host streams over script values in package
// variables from one call of the engine to the next.
package flatecalls

import (
	"bufio"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"strings"
)

type source struct{ data []byte }

func (s *source) Read(p []byte) (int, error) {
	if len(s.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.data[:1])
	s.data = s.data[n:]
	return n, nil
}

type byteSource struct{ source }

func (s *byteSource) ReadByte() (byte, error) {
	var b [1]byte
	_, err := s.Read(b[:])
	return b[0], err
}

type sink struct{ data []byte }

func (s *sink) Write(p []byte) (int, error) {
	s.data = append(s.data, p...)
	return len(p), nil
}

var (
	readers []io.ReadCloser
	writers []*flate.Writer
	sinks   []*sink
	lines   *bufio.Writer
	text    = strings.Repeat("kept over calls ", 20)
)

// Open makes the streams.
func Open() {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, 9)
	io.WriteString(w, text)
	w.Close()
	readers, writers, sinks = nil, nil, nil
	for range 2 {
		readers = append(readers,
			flate.NewReader(&source{data: bytes.Clone(buf.Bytes())}),
			flate.NewReader(&byteSource{source{data: bytes.Clone(buf.Bytes())}}))
	}
	for range 3 {
		s := &sink{}
		w, _ := flate.NewWriter(s, 0)
		sinks = append(sinks, s)
		writers = append(writers, w)
	}
	s := &sink{}
	sinks = append(sinks, s)
	lines = bufio.NewWriterSize(s, 16)
}

// Use reads and writes them, by their methods and by host functions.
func Use() string {
	var out []string
	b := make([]byte, 4)
	for _, r := range readers[:2] {
		n, err := r.Read(b)
		out = append(out, fmt.Sprint(n > 0, err))
	}
	for _, r := range readers[2:] {
		all, err := io.ReadAll(r)
		out = append(out, fmt.Sprint(string(all) == text, err))
	}
	big := strings.Repeat("x", 70000)
	writers[0].Write([]byte(big))
	io.Copy(writers[1], strings.NewReader(big))
	fmt.Fprint(writers[2], big)
	fmt.Fprintf(lines, "%s", big)
	for _, w := range writers {
		w.Close()
	}
	for _, s := range sinks {
		out = append(out, fmt.Sprint(len(s.data) >= 69984))
	}
	return strings.Join(out, ",")
}
