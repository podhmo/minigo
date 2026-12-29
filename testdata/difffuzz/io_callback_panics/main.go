package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/template"
)

type R struct{}

func (R) Read([]byte) (int, error)  { panic("read") }
func (R) Write([]byte) (int, error) { panic("write") }
func (R) String() string            { panic("string") }
func (R) Error() string             { panic("error") }
func (R) Unwrap() error             { panic("unwrap") }
func (R) Is(error) bool             { panic("is") }

type Rd struct{ io.Reader }
type Wr struct{ io.Writer }
type L []int

func (L) Len() int           { return 3 }
func (L) Less(i, j int) bool { panic("less") }
func (L) Swap(i, j int)      {}

type M struct{}

func (M) Foo() string { panic("foo") }

func try(n string, f func() any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	fmt.Println(n, f())
}

func main() {
	try("readall", func() any { _, err := io.ReadAll(R{}); return err })
	try("copy", func() any { _, err := io.Copy(io.Discard, R{}); return err })
	try("copyw", func() any { _, err := io.Copy(R{}, strings.NewReader("x")); return err })
	try("fprint", func() any { _, err := fmt.Fprintln(R{}, "x"); return err })
	try("bufio", func() any { _, err := bufio.NewReader(R{}).ReadString('\n'); return err })
	try("scanner", func() any { return bufio.NewScanner(R{}).Scan() })
	try("bufiow", func() any { w := bufio.NewWriter(R{}); w.WriteString("a"); return w.Flush() })
	try("readfrom", func() any { var b bytes.Buffer; _, err := b.ReadFrom(R{}); return err })
	try("nilr", func() any { _, err := io.ReadAll(Rd{}); return err })
	try("nilw", func() any { _, err := fmt.Fprint(Wr{}, "a"); return err })
	try("nilbuf", func() any { return bufio.NewScanner(Rd{}).Scan() })
	try("sort", func() any { sort.Sort(L{}); return nil })
	try("sortslice", func() any { sort.Slice([]int{1, 2}, func(i, j int) bool { panic("ls") }); return nil })
	try("sortfunc", func() any { slices.SortFunc([]int{1, 2}, func(i, j int) int { panic("sf") }); return nil })
	try("map", func() any { return strings.Map(func(rune) rune { panic("mp") }, "a") })
	try("fields", func() any { return strings.FieldsFunc("a", func(rune) bool { panic("ff") }) })
	try("once", func() any { var o sync.Once; o.Do(func() { panic("once") }); return nil })
	try("is", func() any { return errors.Is(R{}, io.EOF) })
	try("unwrap", func() any { return errors.Unwrap(R{}) })
	try("as", func() any { var e *os.PathError; return errors.As(R{}, &e) })
	try("tmplf", func() any {
		return template.Must(template.New("").Funcs(template.FuncMap{"f": func() string { panic("tf") }}).Parse("{{f}}")).Execute(io.Discard, M{})
	})
	try("tmplw", func() any { return template.Must(template.New("").Parse("a")).Execute(R{}, M{}) })
	try("spr", func() any { return fmt.Sprintf("%v|%s", R{}, R{}) })
	try("errorf", func() any { return fmt.Errorf("%w", R{}) })
	try("sscan", func() any { var a int; _, err := fmt.Fscan(R{}, &a); return err })
}
