package main

import (
	"fmt"
	"image"
	"image/color"
)

func main() {
	p := color.Palette{color.RGBA{1, 2, 3, 4}, color.RGBA{5, 6, 7, 255}}
	c := image.NewPaletted(image.Rect(0, 0, 2, 2), p).At(0, 0)
	fmt.Printf("%T %v\n", c, c)
	r, ok := c.(color.RGBA)
	fmt.Println(r, ok)
}
