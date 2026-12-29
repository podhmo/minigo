package main

import (
	"fmt"
	"strings"
	"text/scanner"
)

type lang struct {
	keys  map[string]int
	scan  scanner.Scanner
	merge func(...lang) lang
}

// The range variable base is not the package's.
func newLang(bases ...lang) lang {
	l := lang{keys: map[string]int{}}
	for _, base := range bases {
		for k, v := range base.keys {
			l.keys[k] = v
		}
	}
	return l
}

func key(k string) lang { return lang{keys: map[string]int{k: 1}} }

// Next is a method of another package's type here.
func parse(l *lang) rune { return l.scan.Next() }

func (l *lang) Next() rune { return rune(len(full.keys)) }

func ident(l lang) lang {
	l.merge = func(ls ...lang) lang {
		base := newLang(ls...)
		var full = base
		parse(&full)
		return base
	}
	return l
}

var full = newLang(arith, key("full"))
var arith = newLang(key("arith"), base)
var other = ident(key("other"))
var base = newLang(key("base"), other)

type entry struct {
	path string
	conf strings.Builder
}

var _ = register("first")

var registry = func() *reg {
	r := &reg{}
	for i := range embedded {
		r.add(embedded[i].Replaced)
	}
	return r
}()

type reg struct{ names []string }

func (r *reg) add(s string) string { r.names = append(r.names, s); return s }

func register(s string) string { return registry.add(s) }

// Filename is a function of this package and a field of scanner.Position:
// a key of a literal may name either.
func Filename() string { return registry.names[0] }

var embedded = []struct {
	Replaced string
	pos      scanner.Position
}{
	{"x", scanner.Position{Filename: "f"}},
	{"y", scanner.Position{Filename: "g"}},
}

func main() {
	fmt.Println(full.keys, arith.keys, base.keys)
	fmt.Println(registry.names, Filename(), entry{}.path == "")
}
