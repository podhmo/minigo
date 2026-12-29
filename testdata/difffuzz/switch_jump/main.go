// A switch over integer constants remembers where a value leads. Every
// switch here runs several times for each value, so that the remembered
// answer is compared as well as the first one.
package main

import (
	"fmt"
	"go/token"
)

type op int

const (
	opA op = iota
	opB
	opC
	opD
	back op = 128
)

var limit = 3

type point struct{ x, y int }

func named(o op) string {
	switch o {
	case opA:
		return "A"
	case opB, opC:
		return "BC"
	case opD | back:
		return "D|back"
	case opA | back:
		return "A|back"
	}
	return "none"
}

func defaultFirst(n int) string {
	switch n {
	default:
		return "default"
	case 1:
		return "one"
	case 2:
		return "two"
	case 3:
		return "three"
	case 1500, -1:
		return "far"
	}
}

func defaultMiddle(n int) (s string) {
	switch n {
	case 1:
		s += "one "
		fallthrough
	case 2:
		s += "two "
	default:
		s += "default "
		fallthrough
	case 3:
		s += "three "
	case 4, 5:
		s += "four "
		if n == 5 {
			break
		}
		s += "not five "
	}
	return s + "end"
}

// the cases read variables, which change between the runs
func variables(n int) string {
	p := point{1, 2}
	p.x += limit
	switch n {
	case 0:
		return "zero"
	case limit:
		return "limit"
	case p.x:
		return "p.x"
	case p.y, -limit:
		return "p.y"
	case 9:
		return "nine"
	}
	return "none"
}

func bytesAndRunes(s string) (out string) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t':
			out += "_"
		case 'a':
			out += "1"
		case 'b':
			out += "2"
		case 0xc3:
			out += "x"
		}
	}
	for _, r := range s {
		switch r {
		case 'a':
			out += "A"
		case 'b':
			out += "B"
		case 'é':
			out += "E"
		case '世':
			out += "W"
		default:
			out += "."
		}
	}
	return out
}

func imported(t token.Token) string {
	switch t {
	case token.ADD, token.SUB:
		return "sum"
	case token.MUL:
		return "product"
	case token.LPAREN:
		return "paren"
	}
	return "other"
}

// one switch, tags of several types
func generic[T int | int8 | op](x T) string {
	switch x {
	case 0:
		return fmt.Sprintf("%T zero", x)
	case 1:
		return fmt.Sprintf("%T one", x)
	case 2:
		return fmt.Sprintf("%T two", x)
	case 3:
		return fmt.Sprintf("%T three", x)
	}
	return fmt.Sprintf("%T other", x)
}

// an interface tag is equal to a case only when the types are
func dynamic(x any) string {
	switch x {
	case 1:
		return "int 1"
	case opB:
		return "op 1"
	case 'a':
		return "rune a"
	case 97:
		return "int 97"
	}
	return "none"
}

// a switch inside the case of another, in a recursion
func nested(n int) int {
	switch n {
	case 0:
		return 1
	case 1, 2:
		switch n + 1 {
		case 1:
			return 10
		case 2:
			return 20 + nested(n-1)
		case 3:
			return 30 + nested(n-1)
		case 4:
			return 40
		}
	case 3:
		return 100 + nested(n-1)
	case 4:
		n = 0
	}
	return n
}

func loop(n int) (count int) {
outer:
	for {
		n++
		switch n {
		case 2:
			continue
		case 3, 4:
			count++
		case 5:
			continue outer
		case 7:
			break outer
		}
		count += 10
	}
	return count
}

func main() {
	for round := 0; round < 3; round++ {
		for _, o := range []op{opA, opB, opC, opD, opD | back, back, 500} {
			fmt.Print(named(o), " ")
		}
		fmt.Println()
		for _, n := range []int{-1, 0, 1, 2, 3, 4, 5, 1500, 1501} {
			fmt.Print(defaultFirst(n), "/", defaultMiddle(n), "; ")
		}
		fmt.Println()
		for n := -4; n < 10; n++ {
			fmt.Print(variables(n), " ")
		}
		fmt.Println()
		limit++
		fmt.Println(bytesAndRunes("ab \té世c"))
		fmt.Println(imported(token.ADD), imported(token.SUB), imported(token.MUL), imported(token.LPAREN), imported(token.RPAREN))
		fmt.Println(generic(1), generic(int8(1)), generic(opB), generic(int8(2)), generic(7), generic(op(0)))
		fmt.Println(dynamic(1), dynamic(opB), dynamic('a'), dynamic(97), dynamic(int8(1)), dynamic(nil), dynamic("a"))
		fmt.Println(nested(0), nested(1), nested(2), nested(3), nested(4), nested(5), loop(0))
	}
}
