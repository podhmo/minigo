// goto may leave a block that declares variables.
package main

import "fmt"

func diff(a, b [][]byte) int { return len(a) + len(b) }
func g(n int) (r int) {
	{
		x := 1
		if n > 0 {
			goto end
		}
		r = x
	}
	r++
end:
	return r
}
func h(n int) int {
	i := 0
	for {
		c := n
		if c > 3 {
			goto end
		}
		n++
		if false {
			l := 1
			_ = l
		}
	}
end:
	i++
	return i
}
func main() { fmt.Println(diff([][]byte{}, make([][]byte, 2)), g(0), g(1), h(1)) }
