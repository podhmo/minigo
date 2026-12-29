package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

type L []int

func (l L) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`"L%d"`, len(l))), nil }

type M map[string]int

func (l M) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`"M%d"`, len(l))), nil }

type E[T any] []T

func (l E[T]) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`"E%d"`, len(l))), nil }

type E2[T any] []T

func (l E2[T]) LogValue() slog.Value { return slog.AnyValue(E[T](l)) }

type T []int

func (l T) MarshalText() ([]byte, error) { return []byte(fmt.Sprintf(`T%d`, len(l))), nil }

type S struct {
	L L
	M M
	E E[int]
	T T
	P *L
	I any
	N []L
	K map[string]M
	O L `json:",omitempty"`
}

func p(v any) { b, err := json.Marshal(v); fmt.Println(string(b), err) }

type W struct{ *csv.Writer }

func main() {
	p(L(nil))
	p(M(nil))
	p(E[int](nil))
	p(T(nil))
	p(S{})
	p(S{I: L(nil), N: []L{nil}, K: map[string]M{"a": nil}})
	p([]any{L(nil), M(nil), E[*S](nil)})
	var l L
	p(l)
	p(&l)
	var x any = l
	p(x)
	p(map[string]any{"a": l})
	var ln []int
	p(L(ln))
	p(E[int](ln))
	p(E2[int](nil))
	a := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if a.Key == "time" {
			return slog.Attr{}
		}
		return a
	}}))
	a.Info("x", "l", l, "m", M(nil), "e", E[int](nil), "e2", E2[int](nil), "t", T(nil), "any", slog.AnyValue(E[int](nil)))
	a.Info("x", "s", S{}, slog.Any("q", l), slog.Group("g", "l", l))
	r := csv.NewReader(strings.NewReader("a,b\n1\n"))
	r.ReuseRecord = true
	_, err := r.ReadAll()
	var pe *csv.ParseError
	fmt.Println(errors.As(err, &pe), pe.Line, pe.Err == csv.ErrFieldCount, errors.Is(err, csv.ErrFieldCount))
	e := &csv.ParseError{StartLine: 1, Line: 2, Column: 3, Err: csv.ErrQuote}
	fmt.Println(e, e.Unwrap())
	var sb strings.Builder
	w := W{csv.NewWriter(&sb)}
	w.Comma = ';'
	w.UseCRLF = true
	w.Write([]string{"a", "b"})
	w.Flush()
	fmt.Printf("%q %v\n", sb.String(), w.Error())
	func(r *csv.Reader, w *csv.Writer) { r.Comma = ':'; fmt.Println(string(r.Comma)) }(csv.NewReader(strings.NewReader("")), nil)
}
