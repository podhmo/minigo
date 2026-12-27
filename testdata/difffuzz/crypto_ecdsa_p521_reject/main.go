// Refusing the signature of crypto_ecdsa_p521_sign for another hash, and a
// made-up one.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
)

const (
	pub = "0401b4aba2fe1de18763580aceb0b7e9afbe9f558c3096b73617ed65abb784d5c43b57c3f71256fd89ac943e6e5214de5d262e5ebb020edd83f8877eb78f5b00e18c5f00a5a56609110bd3ab54538b35e25b488dffc171b70e5f0bc0900b85c04da3469d0d6d5b6df6032c9af928af82f7fafa8c2b29888f299b7b18ec3709c5d838c50e4f"
	sig = "3081870241347c1082df3f0a6678112b00d7f5c24b6cd607254a4e3c50442782cafb95d062f3fbf256eb6d73daa9b914ef13a79138f8ae485223e55b067446944bf814575687024201de4c884f9b84d86c667959304b591a8fa9ed8d51aca402fef930a85aa97ba69f7a04528790b38a7b279deb611dd4c45c9c3489b2bb8fabe574889f5d8cac900557"
)

func main() {
	c := elliptic.P521()
	p, _ := hex.DecodeString(pub)
	key, err := ecdsa.ParseUncompressedPublicKey(c, p)
	if err != nil {
		fmt.Println(err)
		return
	}
	b, _ := hex.DecodeString(sig)
	h := sha256.Sum256([]byte(c.Params().Name))
	h[0]++
	fmt.Println(ecdsa.VerifyASN1(key, h[:], b))
	fmt.Println(ecdsa.Verify(key, h[:], big.NewInt(1), big.NewInt(2)))
}
