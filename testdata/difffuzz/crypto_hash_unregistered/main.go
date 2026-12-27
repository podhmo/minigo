// crypto.Hash.Available without an import of the hash package.
package main

import (
	"crypto"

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
