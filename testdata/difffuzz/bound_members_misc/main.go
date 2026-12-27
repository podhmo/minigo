// Members of bound packages that had no binding.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

func main() {
	b := []byte("  aXbé1  ")
	fmt.Printf("%q %q %q\n", bytes.TrimFunc(b, unicode.IsSpace), bytes.TrimLeftFunc(b, unicode.IsSpace), bytes.TrimRightFunc(b, unicode.IsSpace))
	fmt.Println(bytes.IndexFunc(b, unicode.IsUpper), bytes.LastIndexFunc(b, unicode.IsUpper), bytes.ContainsFunc(b, unicode.IsDigit))
	fs1 := bytes.FieldsFunc(b, unicode.IsSpace)
	fmt.Printf("%T %q\n", fs1, fs1)
	fmt.Printf("%T %q\n", bytes.Map(unicode.ToUpper, b), bytes.Map(func(r rune) rune {
		if r == ' ' {
			return -1
		}
		return r
	}, b))
	fmt.Println(bytes.TrimFunc([]byte("  "), unicode.IsSpace) == nil)
	fmt.Println(strings.Clone("x"), strings.ToValidUTF8("a\xffb", "?"))
	fmt.Println(strings.ToUpperSpecial(unicode.TurkishCase, "i"))
	fr, e := math.Lgamma(-2.5)
	fmt.Println(fr, e, math.FMA(2, 3, 4), math.Ilogb(9), math.Jn(2, 1.5), math.Nextafter32(1, 2), math.Asinh(1))
	fmt.Printf("%T %T\n", e, math.Nextafter32(1, 2))
	fmt.Println(net.IPv4len, net.IPv6len, net.FlagUp|net.FlagLoopback, bufio.MaxScanTokenSize)
	fmt.Println(os.ModeDevice, os.ModeDevice == fs.ModeDevice, os.SEEK_END, os.Getuid() == os.Geteuid(), os.Getpid() > 0)
	fmt.Println(os.Expand("$a-${b}", func(s string) string { return "<" + s + ">" }))
	d := tempDir()
	defer os.RemoveAll(d)
	p := filepath.Join(d, "x")
	os.WriteFile(p, nil, 0644)
	tm := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	fmt.Println(os.Chtimes(p, tm, tm))
	st, _ := os.Stat(p)
	st2, _ := os.Stat(p)
	fmt.Println(st.ModTime().UTC(), os.SameFile(st, st2))
	fmt.Println(os.Chtimes("nope", tm, tm), os.Chown("nope", 1, 1), os.Lchown("nope", 1, 1))
	fmt.Println(regexp.MustCompilePOSIX("a+|b").FindString("xaab"))
}
func tempDir() string {
	d, err := os.MkdirTemp("", "x")
	if err != nil {
		panic(err)
	}
	return d
}
