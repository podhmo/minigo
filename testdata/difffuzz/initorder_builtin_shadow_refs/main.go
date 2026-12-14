package main

import "fmt"

var firstNew = useNew()
var firstMake = useMake()
var later = 1

func useNew() any {
	new := func(x any) any { return x }
	return new(&later)
}

func useMake() any {
	make := func(x any) any { return x }
	return make(&later)
}

func main() { fmt.Println(firstNew != nil, firstMake != nil) }
