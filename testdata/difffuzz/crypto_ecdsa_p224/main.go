// ECDSA over P-224, with deterministic signatures so that both
// toolchains print the same bytes. Each curve has a case of its own, because
// together they are too slow for the race detector.
package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"fmt"
	"math/big"
)

func main() {
	for _, c := range []elliptic.Curve{elliptic.P224()} {
		d := make([]byte, (c.Params().BitSize+7)/8)
		for i := range d[1:] {
			d[i+1] = byte(7*i + 1)
		}
		key, err := ecdsa.ParseRawPrivateKey(c, d)
		if err != nil {
			fmt.Println(err)
			continue
		}
		h := sha256.Sum256([]byte(c.Params().Name))
		sig, err := key.Sign(nil, h[:], crypto.SHA256)
		fmt.Printf("%s %x %v\n", c.Params().Name, sig, err)
		fmt.Println(key.X.Text(16), ecdsa.VerifyASN1(&key.PublicKey, h[:], sig))
		h[0]++
		fmt.Println(ecdsa.VerifyASN1(&key.PublicKey, h[:], sig))
		r, s := big.NewInt(1), big.NewInt(2)
		fmt.Println(ecdsa.Verify(&key.PublicKey, h[:], r, s))
	}
}
