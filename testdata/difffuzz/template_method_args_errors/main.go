package main

import (
	"errors"
	"fmt"
	htmpl "html/template"
	"io"
	"os"
	"text/template"
	"time"
)

type U struct {
	Name string
	F    func(int) int
	At   time.Time
	D    time.Duration
	M    map[string]int
	Next *U
}

func (u *U) Can(p string) bool          { return p == u.Name }
func (u U) Scale(f float64) float64     { return f * 2 }
func (u U) U8(n uint8) uint8            { return n }
func (u U) Fail(n int) (string, error)  { return "", fmt.Errorf("no %d: %w", n, errBad) }
func (u U) Any(x any, ys ...any) string { return fmt.Sprintf("%T%v %v", x, x, ys) }
func (u U) Peer(o *U) string            { return o.Name }
func (u U) Val(o U) string              { return o.Name }
func (u U) Sum(xs ...int) (n int) {
	for _, x := range xs {
		n += x
	}
	return
}
func (u U) HTML(s string) htmpl.HTML                       { return htmpl.HTML("<b>" + s + "</b>") }
func (u U) Boom(n int) int                                 { panic("boom") }
func (u U) LongMethodNameForTruncation(n int) (int, error) { return 0, errBad }

var errBad = errors.New("bad")

type exec interface{ Execute(io.Writer, any) error }

func main() {
	u := &U{Name: "bob", F: func(i int) int { return i }, At: time.Unix(0, 0).UTC(), D: 1500 * time.Millisecond, M: map[string]int{"a": 1}, Next: &U{Name: "eve"}}
	for _, s := range []string{
		`{{if .Can "bob"}}yes{{else}}no{{end}} {{.Next.Can "bob"}} {{"eve" | .Next.Can}}`,
		`{{.Scale 3}} {{.Scale 1.5}} {{.U8 200}}`,
		`{{.U8 300}}`,
		`{{.Fail 3}}`,
		`{{.Any 1 "a" 2.5}} {{.Any nil}} {{.Any .M}}`,
		`{{.Peer .Next}} {{.Peer .}} {{.Val .Next}} {{.Val .}}`,
		`{{.Sum}} {{.Sum 1 2 3}} {{.Sum 1 2 | .Sum 4}}`,
		`{{.HTML "<i>"}}`,
		`{{.At.Format "2006-01-02"}} {{.At.Year}} {{(.At.Add 5000000000).Second}} {{.D.Round 1000000000}}`,
		`{{.F 3}}`,
		`{{call .F 3}}`,
		`{{.M.a 3}}`,
		`{{.Can "a" "b"}}`,
		`{{.Name.Foo 1}}`,
		`{{.LongMethodNameForTruncation 1}}`,
		`{{define "x"}}[{{.Can "bob"}}]{{end}}{{template "x" .}}{{with $y := .Next}}{{$y.Can "eve"}}{{end}}`,
		`{{range $i, $e := .M}}{{$.Sum $e $i.x}}{{end}}`,
		`{{and (.Can "bob") (.Can "eve")}} {{not (.Can "x")}} {{printf "%v" (.Can "x")}}`,
		`{{.Any (.Sum 1 2)}} {{len (.Any 1)}}`,
	} {
		tt, err := template.New("t").Parse(s)
		if err != nil {
			fmt.Println(err)
			continue
		}
		ht := htmpl.Must(htmpl.New("h").Parse(s))
		for _, e := range []exec{tt, ht} {
			for range 2 {
				err := e.Execute(os.Stdout, u)
				if err != nil {
					fmt.Print(" ERR ", err, " ", errors.Is(err, errBad))
					var x template.ExecError
					fmt.Print(errors.As(err, &x), x.Name)
				}
				fmt.Println()
			}
		}
	}
}
