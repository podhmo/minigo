// crypto.Hash.New after a blank import of the hash package.
package main

import (
	"crypto"
	_ "crypto/md5"
	_ "crypto/sha1"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"fmt"
)

func main() {
	for _, h := range []crypto.Hash{crypto.MD5, crypto.SHA1, crypto.SHA224, crypto.SHA256, crypto.SHA384, crypto.SHA512, crypto.SHA512_256} {
		fmt.Print(h, h.Available(), h.Size())
		if h.Available() {
			w := h.New()
			w.Write([]byte("abc"))
			fmt.Printf(" %x", w.Sum(nil))
		}
		fmt.Println()
	}
}
