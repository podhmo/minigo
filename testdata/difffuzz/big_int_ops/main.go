// math/big on numbers of more than 700 bits: squares, powers, quotients.
package main

import (
	"fmt"
	"hash/crc32"
	"math/big"
)

func h(x *big.Int) uint32  { return crc32.ChecksumIEEE([]byte(x.String())) }
func hb(x *big.Int) uint32 { return crc32.ChecksumIEEE(x.Bytes()) }
func main() {
	five := big.NewInt(5)
	for _, n := range []int64{10, 50, 100, 300, 600, 1000, 1074, 3000} {
		p := new(big.Int).Exp(five, big.NewInt(n), nil)
		q := big.NewInt(1)
		for i := int64(0); i < n; i++ {
			q.Mul(q, five)
		}
		fmt.Println("exp", n, p.Cmp(q), hb(p), hb(q), h(p))
		m := new(big.Int).Mul(p, big.NewInt(281477119))
		fmt.Println("mul", hb(m))
		sh := new(big.Int).Lsh(big.NewInt(1), uint(n)+7)
		fmt.Println("lsh", hb(sh))
		m = m.Mul(m, m)
		fmt.Println("sqr", hb(m))
		m2 := new(big.Int).Quo(m, p)
		fmt.Println("quo", hb(m2))
		m3 := m.Quo(m, sh)
		fmt.Println("quo2", hb(m3))
		fmt.Println("add", hb(m3.Add(m3, p)), hb(new(big.Int).Rsh(m3, 1)), hb(new(big.Int).Sub(p, m3)))
		fmt.Println("gcd", new(big.Int).GCD(nil, nil, p, new(big.Int).Mul(q, five)).Cmp(p))
	}
}
