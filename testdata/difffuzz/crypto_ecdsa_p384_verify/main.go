// Verifying the signature of crypto_ecdsa_p384_sign, then the same one for
// another hash, then a made-up one.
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
	pub = "040c4ac8ec0f240e9d39ca8273bfa23e56ae402b4d21353e10e257bdcf226c2493b1551ebba7ec9bbc6b8cddd2203d63e04f7a7c85488c1af5f0f564df9830aaa64a0144a192c92563542d9745d32cc3a23dbd9ae610fd6d8b07fffe71a3df21d5"
	sig = "306402307efb46e3585161b99159264ef409d1860c7f866efe3e09a3bdd5078ea7e010bed3cdd274b681f51781dfa824d5c7ac0c023052b7b4a6d34c7b1fe62fc437216ac3635540ad9611ff7ac4deaec4c0ac296a9e7f0dba78280a14e53d30fef387ff5a8b"
)

func main() {
	c := elliptic.P384()
	p, _ := hex.DecodeString(pub)
	key, err := ecdsa.ParseUncompressedPublicKey(c, p)
	if err != nil {
		fmt.Println(err)
		return
	}
	b, _ := hex.DecodeString(sig)
	h := sha256.Sum256([]byte(c.Params().Name))
	fmt.Println(ecdsa.VerifyASN1(key, h[:], b))
	h[0]++
	fmt.Println(ecdsa.VerifyASN1(key, h[:], b))
	fmt.Println(ecdsa.Verify(key, h[:], big.NewInt(1), big.NewInt(2)))
}
