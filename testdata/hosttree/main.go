package main

import "example.com/hosttree"

// Len binds a recursive host type with := before using it.
func Len() int {
	t := hosttree.Make()
	t = append(t, nil)
	return len(t)
}
