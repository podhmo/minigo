package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

type img struct{}

func (img) ColorModel() color.Model { return color.RGBAModel }
func (img) Bounds() image.Rectangle { return image.Rect(0, 0, 1, 1) }
func (img) At(x, y int) color.Color { panic("pixel failure") }

func main() {
	defer func() { fmt.Println("recovered:", recover()) }()
	var b bytes.Buffer
	fmt.Println(png.Encode(&b, img{}))
}
