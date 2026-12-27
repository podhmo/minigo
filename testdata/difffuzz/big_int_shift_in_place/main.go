// big.Int shifts whose result is the operand itself.
package main

import (
	"fmt"
	"math/big"
)

func main() {
	x := new(big.Int).Exp(big.NewInt(3), big.NewInt(500), nil)
	x.Lsh(x, 3)
	fmt.Println(x)
	x.Lsh(x, 131)
	fmt.Println(x)
	x.Rsh(x, 197)
	fmt.Println(x)
	x.Rsh(x, 1)
	fmt.Println(x)
}
