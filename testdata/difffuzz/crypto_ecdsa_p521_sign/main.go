// Signing with ECDSA over P-521. The signature is
// deterministic, so that both toolchains print the same bytes. Signing and
// verifying are separate cases, because together they are too slow for the
// race detector.
package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"fmt"
)

func main() {
	c := elliptic.P521()
	d := make([]byte, (c.Params().BitSize+7)/8)
	for i := range d[1:] {
		d[i+1] = byte(7*i + 1)
	}
	key, err := ecdsa.ParseRawPrivateKey(c, d)
	if err != nil {
		fmt.Println(err)
		return
	}
	h := sha256.Sum256([]byte(c.Params().Name))
	sig, err := key.Sign(nil, h[:], crypto.SHA256)
	fmt.Printf("%s %x %v\n", c.Params().Name, sig, err)
	fmt.Println(key.X.Text(16))
}
