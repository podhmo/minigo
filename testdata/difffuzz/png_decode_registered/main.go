package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
)

func main() {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		panic(err)
	}
	cfg, configFormat, configErr := image.DecodeConfig(bytes.NewReader(b.Bytes()))
	_, format, err := image.Decode(&b)
	fmt.Println(format, err, configFormat, configErr, cfg.Width, cfg.Height)
}
