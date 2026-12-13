package main

import (
	"fmt"
	"hash/crc32"
)

func main() {
	fmt.Println(crc32.ChecksumIEEE([]byte("hello")))
	h := crc32.NewIEEE()
	_, _ = h.Write([]byte("hello"))
	fmt.Println(h.Sum32())
	var zero crc32.Table
	fmt.Println(len(zero))
}
