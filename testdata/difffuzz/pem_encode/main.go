// pem.Encode.
package main

import (
	"bytes"
	"encoding/pem"
	"fmt"
)

func main() {
	b := pem.EncodeToMemory(&pem.Block{Type: "X", Bytes: []byte("hello")})
	fmt.Printf("%s", b)
	var buf bytes.Buffer
	fmt.Println(pem.Encode(&buf, &pem.Block{Type: "X", Headers: map[string]string{"a": "b"}, Bytes: []byte("hello")}))
	fmt.Print(buf.String())
}
