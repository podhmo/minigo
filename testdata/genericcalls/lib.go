// Package genericcalls calls a generic function many times.
package genericcalls

func at[I ~int | ~int32](b []byte, i I) byte {
	b = b[i : i+8]
	return b[0]
}

// Run calls a generic function n times with a slice of size bytes.
func Run(size, n int) {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i)
	}
	for range n {
		at(b, int32(3))
	}
}
