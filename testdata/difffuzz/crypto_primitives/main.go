package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha3"
	"crypto/sha512"
	"crypto/subtle"
	"fmt"
)

func main() {
	msg := []byte("hello")
	fmt.Printf("md5 %x\n", md5.Sum(msg))
	fmt.Printf("sha1 %x\n", sha1.Sum(msg))
	fmt.Printf("sha512 %x\n", sha512.Sum512(msg))
	fmt.Printf("sha3 %x\n", sha3.Sum256(msg))
	fmt.Printf("sha3 long %x\n", sha3.Sum512(make([]byte, 300)))

	mac := hmac.New(sha512.New, []byte("key"))
	mac.Write(msg)
	fmt.Printf("hmac %x\n", mac.Sum(nil))

	block, err := aes.NewCipher(make([]byte, 16))
	if err != nil {
		panic(err)
	}
	out := make([]byte, 16)
	block.Encrypt(out, []byte("0123456789abcdef"))
	fmt.Printf("aes %x\n", out)
	block.Decrypt(out, out)
	fmt.Printf("%s\n", out)

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	nonce := make([]byte, 12)
	sealed := gcm.Seal(nil, nonce, []byte("a message longer than a block"), msg)
	fmt.Printf("gcm %x\n", sealed)
	opened, err := gcm.Open(nil, nonce, sealed, msg)
	fmt.Printf("%s %v\n", opened, err)
	sealed[0] ^= 1
	_, err = gcm.Open(nil, nonce, sealed, msg)
	fmt.Println(err)

	cipher.NewCTR(block, make([]byte, 16)).XORKeyStream(out, out)
	fmt.Printf("ctr %x\n", out)
	cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, out)
	fmt.Printf("cbc %x\n", out)

	x := []byte("0123456789abcdefghi")
	fmt.Println(subtle.XORBytes(x[1:], x[1:], []byte("0123456789")), x)
}
