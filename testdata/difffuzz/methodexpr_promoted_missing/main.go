package main

import "fmt"

type Inner struct{}

type Outer struct{ *Inner }

func main() {
	fmt.Println("before")
	var a *Outer
	f := (*Outer).Missing
	fmt.Println(f, a)
}
