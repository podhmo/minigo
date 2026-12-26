package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
)

func main() {
	fmt.Println(subtle.ConstantTimeCompare([]byte("abc"), []byte("abc")), subtle.ConstantTimeCompare([]byte("abc"), []byte("abd")))
	fmt.Println(subtle.ConstantTimeByteEq(1, 1), subtle.ConstantTimeByteEq(1, 2))
	fmt.Println(subtle.ConstantTimeEq(-1, -1), subtle.ConstantTimeEq(1, -1))
	fmt.Println(subtle.ConstantTimeLessOrEq(1, 2), subtle.ConstantTimeLessOrEq(3, 2))
	fmt.Println(subtle.ConstantTimeSelect(1, 10, 20), subtle.ConstantTimeSelect(0, 10, 20))
	m := hmac.New(sha256.New, []byte("k"))
	m.Write([]byte("x"))
	fmt.Println(hmac.Equal(m.Sum(nil), m.Sum(nil)))
}
