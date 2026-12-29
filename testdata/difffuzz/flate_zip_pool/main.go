// archive/zip over compress/flate: pooled writers and readers, a
// registered compressor, a script writer below, and concurrent readers.
package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"strings"
	"sync"
)

type sink struct{ buf []byte }

func (s *sink) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	return len(p), nil
}

type counting struct {
	*flate.Writer
	n *int
}

func (c counting) Write(p []byte) (int, error) {
	*c.n += len(p)
	return c.Writer.Write(p)
}

func main() {
	s := &sink{}
	zw := zip.NewWriter(s)
	n := 0
	for i := range 6 {
		if i == 3 {
			zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
				fw, err := flate.NewWriter(w, flate.BestCompression)
				return counting{fw, &n}, err
			})
		}
		w, err := zw.Create(fmt.Sprintf("dir/%d.txt", i))
		if err != nil {
			fmt.Println(err)
			return
		}
		io.WriteString(w, strings.Repeat(fmt.Sprint("file", i, " "), 300*i))
	}
	fmt.Println(zw.Close(), n)

	zr, err := zip.NewReader(bytes.NewReader(s.buf), int64(len(s.buf)))
	fmt.Println(len(zr.File), err)
	lens := make([]int, len(zr.File))
	var wg sync.WaitGroup
	for i, f := range zr.File {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rc, err := f.Open()
			if err != nil {
				panic(err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil || uint64(len(b)) != f.UncompressedSize64 {
				panic(fmt.Sprint(err, len(b)))
			}
			lens[i] = len(b)
		}()
	}
	wg.Wait()
	fmt.Println(lens)

	used := 0
	zr.RegisterDecompressor(zip.Deflate, func(r io.Reader) io.ReadCloser {
		used++
		return flate.NewReader(r)
	})
	b, err := io.ReadAll(must(zr.Open("dir/5.txt")))
	fmt.Println(len(b), err, used)

	bad := bytes.Clone(s.buf)
	off, _ := zr.File[2].DataOffset()
	bad[off] ^= 0xff
	zr, _ = zip.NewReader(bytes.NewReader(bad), int64(len(bad)))
	_, err = io.ReadAll(must(zr.File[2].Open()))
	fmt.Println(err)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
