// json.Decoder returns the error of a script reader.
package main

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
)

var boom = errors.New("boom")

type E struct{ c int }

func (e *E) Error() string { return "E" }

type r struct {
	e error
	n int
}

func (r *r) Read(b []byte) (int, error) {
	if r.n == 0 {
		r.n = 1
		return copy(b, "{\"a\":1"), nil
	}
	return 0, r.e
}
func main() {
	for _, e := range []error{boom, &E{4}, io.ErrUnexpectedEOF} {
		var v any
		err := json.NewDecoder(&r{e: e}).Decode(&v)
		fmt.Println(err, err == e)
		_, err = csv.NewReader(&r{e: e}).ReadAll()
		fmt.Println(err, err == e)
		err = xml.NewDecoder(&r{e: e}).Decode(&struct{}{})
		fmt.Println(err, err == e)
		_, err = io.ReadAll(&r{e: e})
		fmt.Println(err, err == e)
	}
}
