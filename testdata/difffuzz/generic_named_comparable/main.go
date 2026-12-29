package main

import "fmt"

type C comparable
type value[T C] struct{ val T }

func main() { var s value[string]; fmt.Println(s.val == "") }
