package main

import "fmt"

var seq int

func next() int { seq++; return seq }

var first = [len(later)]int{next()}
var typed [len(later)]int = [1]int{next()}
var later = [1]int{next()}

func main() { fmt.Println(first[0], typed[0], later[0]) }
