package main

import "fmt"

type color int

func (c color) String() string {
	if c == 1 {
		return "red"
	}
	return "other"
}
func main() { fmt.Println(color(1), fmt.Sprintf("%s", color(2))) }
