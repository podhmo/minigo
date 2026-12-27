// ECDSA over every NIST curve, with deterministic signatures so that both
// toolchains print the same bytes.
package main

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"fmt"
	"math/big"
)

func main() {
	for _, c := range []elliptic.Curve{elliptic.P224(), elliptic.P256(), elliptic.P384(), elliptic.P521()} {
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

	a, _ := ecdh.P256().NewPrivateKey(append(make([]byte, 31), 5))
	b, _ := ecdh.P256().NewPrivateKey(append(make([]byte, 31), 9))
	x, err := a.ECDH(b.PublicKey())
	y, _ := b.ECDH(a.PublicKey())
	fmt.Printf("%x %v %v\n", x, string(x) == string(y), err)
}
