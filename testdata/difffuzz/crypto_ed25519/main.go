package main

import (
	"crypto/ed25519"
	"fmt"
)

func main() {
	seed := make([]byte, 32)
	for i := range 2 {
		seed[0] = byte(i)
		key := ed25519.NewKeyFromSeed(seed)
		sig := ed25519.Sign(key, []byte("hello"))
		fmt.Printf("%x\n", sig)
		pub := key.Public().(ed25519.PublicKey)
		fmt.Println(ed25519.Verify(pub, []byte("hello"), sig), ed25519.Verify(pub, []byte("hullo"), sig))
	}
	pub, key, err := ed25519.GenerateKey(nil)
	fmt.Println(ed25519.Verify(pub, []byte("hello"), ed25519.Sign(key, []byte("hello"))), err)
}
