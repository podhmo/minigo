package main

import (
	"fmt"
	"image/color"
)

func main() {
	r := color.RGBA{1, 2, 3, 4}
	c := color.Palette{r}[0]
	fmt.Println(c == color.Color(r), c == r, r == c, c == c)
	d := color.RGBAModel.Convert(r)
	fmt.Println(d == color.Color(r), d == r, r == d, d == c)
	switch c {
	case r:
		fmt.Println("yes")
	default:
		fmt.Println("no")
	}
	m := map[color.Color]int{r: 1}
	fmt.Println(m[c], m[d], m[r])
}
