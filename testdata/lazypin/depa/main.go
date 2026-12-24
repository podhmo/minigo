package depa

var n int

func init() { n = 10 }

func Next() int {
	n++
	return n
}

// Uncalled must remain uncompiled when execution only reaches Next.
func Uncalled() int {
	panic("depa.Uncalled executed")
}
