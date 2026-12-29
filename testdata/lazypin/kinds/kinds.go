// Package kinds declares constants whose methods need the initializer.
package kinds

type Kind int

const (
	A Kind = iota + 1
	B
)

const Untyped = 7

var names map[Kind]string

func init() { names = map[Kind]string{A: "a", B: "b"} }

func (k Kind) String() string { return names[k] }

func (k Kind) MarshalText() ([]byte, error) { return []byte(names[k]), nil }
