package main

import "fmt"

type buf []byte

func (b *buf) adv(n int) { *b = (*b)[n:] }

type it struct{ b buf }

func (z *it) next() int { z.b.adv(1); return len(z.b) }
func main()             { z := it{b: buf("abc")}; fmt.Println(z.next(), z.next()) }
