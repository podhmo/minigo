package main

import (
	"fmt"
	"math/rand"
)

type fixed struct{}

func (fixed) Int63() int64 { return 42 }
func (fixed) Seed(int64)   {}

type fixed64 struct{}

func (fixed64) Int63() int64   { return 42 }
func (fixed64) Seed(int64)     {}
func (fixed64) Uint64() uint64 { return 1<<63 + 5 }

func main() {
	fmt.Println(rand.New(fixed{}).Int63())
	fmt.Println(rand.New(fixed64{}).Uint64())
}
