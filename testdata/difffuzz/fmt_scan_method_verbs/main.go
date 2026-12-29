package main

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
)

type Hex int

func (h *Hex) Scan(s fmt.ScanState, verb rune) error {
	s.SkipSpace()
	w, ok := s.Width()
	tok, err := s.Token(false, func(r rune) bool { return strings.ContainsRune("0123456789abcdef", r) })
	if err != nil {
		return err
	}
	if len(tok) == 0 {
		return errors.New("no hex")
	}
	fmt.Println("verb", string(verb), w, ok)
	*h = 0
	for _, c := range string(tok) {
		*h = *h*16 + Hex(strings.IndexRune("0123456789abcdef", c))
	}
	return nil
}

type Word struct{ s string }

func (w *Word) Scan(s fmt.ScanState, verb rune) error {
	for {
		r, _, err := s.ReadRune()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if r == ' ' {
			return s.UnreadRune()
		}
		w.s += string(r)
	}
}

type Bad struct{}

func (Bad) Scan(fmt.ScanState, rune) error { panic("boom") }

func main() {
	var h Hex
	var n int
	var w Word
	fmt.Println(fmt.Sscan("ff 12 word", &h, &n, &w))
	fmt.Println(int(h), n, w)
	fmt.Println(fmt.Sscanf("a:12", "%3v:%d", &h, &n))
	fmt.Println(int(h), n)
	fmt.Println(fmt.Sscan("zz", &h))
	var b big.Int
	fmt.Println(fmt.Sscan("123456789012345678901234567890", &b))
	fmt.Println(&b)
	fmt.Println(fmt.Fscanf(strings.NewReader("0x1f"), "%v", &b))
	fmt.Println(&b)
	var i fmt.Scanner = &w
	fmt.Println(fmt.Sscan("more", i))
	fmt.Println(w)
	defer func() { fmt.Println(recover()) }()
	fmt.Sscan("x", Bad{})
}
