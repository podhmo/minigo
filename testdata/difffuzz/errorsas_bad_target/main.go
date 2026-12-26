// errors.As panics on a target it can never store an error in, but only
// once there is an error to look at.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"time"
)

type E struct{ N int }

func (E) Error() string { return "e" }

type P struct{ N int }

func (*P) Error() string { return "p" }

type NoErr struct{ N int }

type IntErr struct{}

func (IntErr) Error() int { return 1 }

type Emb struct{ E }
type EmbP struct{ *P }
type EmbI struct{ error }

type Str string

func (Str) Error() string { return "str" }

type Fn func()

func (Fn) Error() string { return "fn" }

type Sl []error

func (Sl) Error() string { return "sl" }

type Gen[T any] struct{ V T }

func (Gen[T]) Error() string { return "gen" }

type Via struct{}

func (Via) Error() string { return "via" }
func (Via) As(any) bool {
	fmt.Println("As called")
	return true
}

type Iface interface{ Foo() }
type NamedErr error
type Alias = E
type PE *E

func try(name string, err error, target any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%s: panic %T %v\n", name, r, r)
		}
	}()
	fmt.Printf("%s: %v\n", name, errors.As(err, target))
}

func generic[T any](name string, err error) {
	var t T
	try(name, err, &t)
	s := struct{ F T }{}
	try(name+" field", err, &s.F)
}

func main() {
	e := errors.New("x")
	try("nil", e, nil)
	try("nil err", nil, nil)
	try("nil err int", nil, 3)
	try("value", e, E{})
	try("int", e, 3)
	try("string", e, "s")
	try("slice", e, []E{{}})
	try("map", e, map[string]E{})
	try("func", e, func() {})
	try("chan", e, make(chan int))
	var np *E
	var npp **P
	var ni *error
	try("nil ptr", e, np)
	try("nil ptrptr", e, npp)
	try("nil *error", e, ni)
	try("nil PE", e, PE(nil))
	try("PE", e, PE(&E{}))
	try("nil PE match", E{}, PE(nil))
	try("nil ptr match", E{}, np)
	try("own As", Via{}, new(int))
	try("own As ok", Via{}, new(E))
	try("own As wrapped", fmt.Errorf("w %w", Via{}), new(string))

	generic[int]("*int", e)
	generic[string]("*string", e)
	generic[NoErr]("*NoErr", e)
	generic[*NoErr]("**NoErr", e)
	generic[P]("*P", e)
	generic[*P]("**P", e)
	generic[**P]("***P", e)
	generic[E]("*E", e)
	generic[*E]("**E", e)
	generic[**E]("***E", e)
	generic[IntErr]("*IntErr", e)
	generic[Emb]("*Emb", e)
	generic[EmbP]("*EmbP", e)
	generic[EmbI]("*EmbI", e)
	generic[*EmbI]("**EmbI", e)
	generic[Str]("*Str", e)
	generic[Fn]("*Fn", e)
	generic[Sl]("*Sl", e)
	generic[Gen[int]]("*Gen", e)
	generic[*Gen[string]]("**Gen", e)
	generic[Alias]("*Alias", e)
	generic[Iface]("*Iface", e)
	generic[NamedErr]("*NamedErr", e)
	generic[error]("*error", e)
	generic[any]("*any", e)
	generic[interface{ Timeout() bool }]("*timeout", e)
	generic[[]error]("*[]error", e)
	generic[[1]E]("*[1]E", e)
	generic[map[string]error]("*map", e)
	generic[func() error]("*func", e)
	generic[struct{ error }]("*struct", e)
	generic[bool]("*bool", e)

	generic[*fs.PathError]("**PathError", e)
	generic[fs.PathError]("*PathError", e)
	generic[*os.LinkError]("**LinkError", e)
	generic[*os.SyscallError]("**SyscallError", e)
	generic[*strconv.NumError]("**NumError", e)
	generic[strconv.NumError]("*NumError", e)
	generic[*json.SyntaxError]("**SyntaxError", e)
	generic[*json.UnmarshalTypeError]("**UnmarshalTypeError", e)
	generic[*json.MarshalerError]("**MarshalerError", e)
	generic[*url.Error]("**url.Error", e)
	generic[*exec.Error]("**exec.Error", e)
	generic[*exec.ExitError]("**ExitError", e)
	generic[*time.ParseError]("**ParseError", e)
	generic[time.Duration]("*Duration", e)
	generic[*time.Time]("**Time", e)
	generic[context.Context]("*Context", e)
	try("new", e, new(fs.PathError))
	try("ptr value", e, &fs.PathError{})

	// a type that matches stays fine
	var x E
	try("match", E{1}, &x)
	ok := func() (ok bool) {
		defer func() { ok = recover() != nil }()
		_, r := errors.AsType[E](e)
		return r
	}()
	fmt.Println(ok)
}
