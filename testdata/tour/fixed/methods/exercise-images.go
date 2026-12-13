package main

import (
	"image"
	"image/color"

	"golang.org/x/tour/pic"
)

type Image struct{}

func (Image) ColorModel() color.Model { return color.RGBAModel }
func (Image) Bounds() image.Rectangle { return image.Rect(0, 0, 256, 256) }
func (Image) At(x, y int) color.Color {
	c := uint8(x ^ y)
	return color.RGBA{R: c, G: c, B: 255, A: 255}
}

func main() {
	m := Image{}
	pic.ShowImage(m)
}
