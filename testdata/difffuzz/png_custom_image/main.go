package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

type Img struct{}

func (Img) ColorModel() color.Model { return color.RGBAModel }
func (Img) Bounds() image.Rectangle { return image.Rect(0, 0, 1, 1) }
func (Img) At(x, y int) color.Color {
	return color.RGBA{R: 1, G: 2, B: 3, A: 255}
}

func main() {
	var buf bytes.Buffer
	if err := png.Encode(&buf, Img{}); err != nil {
		fmt.Println("encode:", err)
		return
	}
	img, err := png.Decode(&buf)
	if err != nil {
		fmt.Println("decode:", err)
		return
	}
	b := img.Bounds()
	r, g, bl, a := img.At(0, 0).RGBA()
	fmt.Println(b.Dx(), b.Dy(), r, g, bl, a)
}
