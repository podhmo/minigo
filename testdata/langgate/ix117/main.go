package main

import "unicode"

// a local named like a package-level function or type is indexed, not
// instantiated.

func text(s []byte) int { return len(s) }

type kind int

func Param(text []byte, i int) int { return int(text[i]) }

func Local() int {
	kind := []int{4, 5}
	i := 1
	return kind[i] + Param([]byte{1, 2}, 1) + text(nil)
}

// Table indexes an exported variable of another package with values that
// could be spelled as types elsewhere.
func Table() int {
	v := struct{ k string }{"Greek"}
	k := &v.k
	n := 0
	if unicode.Scripts[v.k] == unicode.Scripts[*k] && unicode.Scripts["Gr"+"eek"] != nil {
		n++
	}
	return n
}

func main() {}
