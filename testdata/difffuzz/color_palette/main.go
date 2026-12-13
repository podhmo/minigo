package main

import (
	"fmt"
	"image/color"
)

func main() {
	p := color.Palette{color.Black, color.White}
	fmt.Println(len(p), p.Index(color.White), p.Convert(color.White) == color.White)
}
