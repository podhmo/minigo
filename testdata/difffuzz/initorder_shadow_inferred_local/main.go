package main

import "fmt"

type holder struct{ read int }
type other struct{}

func (other) read() any { return &later }
func makeOther() other  { return other{} }

var first = f(holder{})
var later = 1

func f(h holder) any {
	if true {
		h := makeOther()
		return h.read()
	}
	return nil
}

func main() { fmt.Println(first != nil) }
