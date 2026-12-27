// ECDH: both sides agree on the secret.
package main

import (
	"crypto/ecdh"
	"fmt"
)

func main() {
	a, _ := ecdh.P256().NewPrivateKey(append(make([]byte, 31), 5))
	b, _ := ecdh.P256().NewPrivateKey(append(make([]byte, 31), 9))
	x, err := a.ECDH(b.PublicKey())
	y, _ := b.ECDH(a.PublicKey())
	fmt.Printf("%x %v %v\n", x, string(x) == string(y), err)
}
