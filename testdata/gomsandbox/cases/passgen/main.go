package main

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
)

const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%^&*-_=+"

func main() {
	n := 16
	self := false
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		if args[i] == "-n" {
			i++
			v, e := strconv.Atoi(args[i])
			if e != nil {
				usage()
			}
			n = v
		} else if args[i] == "-selfcheck" {
			self = true
		} else {
			usage()
		}
	}
	if n <= 0 {
		usage()
	}
	var b strings.Builder
	for len(b.String()) < n {
		x, e := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if e != nil {
			panic(e)
		}
		b.WriteByte(alphabet[x.Int64()])
	}
	pw := b.String()
	if self {
		ok := len(pw) == n
		for _, r := range pw {
			if !strings.ContainsRune(alphabet, r) {
				ok = false
			}
		}
		fmt.Printf("len=%d alphabet=%v\n", len(pw), ok)
	} else {
		fmt.Println(pw)
	}
}
func usage() { fmt.Fprintln(os.Stderr, "usage: passgen [-n LEN]"); os.Exit(2) }
