// A function that returns a view of numbers as bytes, whose callers only
// read it, directly or in functions they pass it to.
package main

import (
	"bytes"
	"fmt"
	"unsafe"
)

func view(in []rune) []byte {
	if len(in) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&in[0])), len(in)*4)
}

func index(in []rune, r rune) int { return indexBytes(view(in), r) }

func indexBytes(haystack []byte, r rune) int {
	one := [1]rune{r}
	needle := view(one[:])
	start := 0
	for {
		i := bytes.Index(haystack[start:], needle)
		if i < 0 {
			return -1
		}
		if i += start; i%4 == 0 {
			return i / 4
		}
		start = i + 1
	}
}

type finder struct{ in []rune }

func (f finder) last(find []rune) int {
	hay := view(f.in)
	needle := view(find)
	return bytes.LastIndex(hay, needle) / 4
}

func main() {
	in := []rune("xaあxいa")
	fmt.Println(index(in, 'あ'), index(in, 'い'), index(in, 'q'), index(nil, 'a'))
	in[0] = 'い' // the next view sees it
	fmt.Println(index(in, 'い'), finder{in}.last([]rune("xい")))
}
