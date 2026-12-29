package main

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

func main() {}
