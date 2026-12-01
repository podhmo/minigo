package main

import (
	"bufio"
	"fmt"
	"os"
	"unicode"
)

type parser struct {
	s string
	i int
}

func (p *parser) parse() int { v := p.expr(); return v }
func (p *parser) expr() int {
	v := p.term()
	for p.eat('+') {
		v += p.term()
	}
	return v
}
func (p *parser) term() int {
	v := p.factor()
	for p.eat('*') {
		v *= p.factor()
	}
	return v
}
func (p *parser) factor() int {
	p.space()
	if p.eat('(') {
		v := p.expr()
		p.eat(')')
		return v
	}
	n := 0
	for p.i < len(p.s) && unicode.IsDigit(rune(p.s[p.i])) {
		n = n*10 + int(p.s[p.i]-'0')
		p.i++
	}
	return n
}
func (p *parser) eat(c byte) bool {
	p.space()
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}
func (p *parser) space() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n') {
		p.i++
	}
}
func main() {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		p := &parser{s: sc.Text()}
		fmt.Println(p.parse())
	}
}
