package main

import (
	"fmt"
	"math/big"
)

type B struct {
	in  *big.Int
	arr [2]big.Word
}

func (z *B) inner(t *big.Int) *big.Int {
	t.SetBits(z.arr[:])
	if z.in != nil {
		return z.in
	}
	return t
}
func (z *B) String() string { var t big.Int; return z.inner(&t).String() }
func (z *B) Scan(s fmt.ScanState, ch rune) error {
	var t big.Int
	zi := z.inner(&t)
	if err := zi.Scan(s, ch); err != nil {
		return err
	}
	z.in = zi
	return nil
}

func main() {
	var x B
	n, err := fmt.Sscanf("123", "%d", &x)
	fmt.Println(n, err, x.in)
	fmt.Println(x.String())
	var y B
	n, err = fmt.Sscan("0x1f", &y)
	fmt.Println(n, err, y.String())
}
