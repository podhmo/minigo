package main

import (
	"fmt"
	"image"
	"image/color"
)

func show(n string, c any) {
	_, ok := c.(color.RGBA)
	_, ok2 := c.(*color.RGBA)
	fmt.Printf("%s %T %v %v %v\n", n, c, c, ok, ok2)
}

func main() {
	r := color.RGBA{1, 2, 3, 4}
	show("lit", r)
	show("ptr", &r)
	p := color.Palette{r, &r, color.Gray{3}}
	show("pal0", p[0])
	show("pal1", p[1])
	show("conv", p.Convert(r))
	im := image.NewPaletted(image.Rect(0, 0, 2, 2), p)
	show("at", im.At(0, 0))
	show("palette", im.Palette[0])
	im.SetColorIndex(1, 1, 2)
	show("gray", im.At(1, 1))
	u := image.NewUniform(r)
	show("uni", u.C)
	show("uniat", u.At(0, 0))
	u2 := &image.Uniform{C: r}
	show("uni2", u2.C)
	rg := image.NewRGBA(image.Rect(0, 0, 1, 1))
	rg.Set(0, 0, r)
	show("rgat", rg.At(0, 0))
	show("rgba", rg.RGBAAt(0, 0))
	show("model", color.RGBAModel.Convert(r))
	show("modelg", color.GrayModel.Convert(r))
	var c color.Color = r
	show("iface", c)
	cs := []color.Color{r, color.White}
	show("cs", cs[0])
	p2 := append(color.Palette{}, r)
	show("append", p2[0])
	p2[0] = r
	show("setidx", p2[0])
	p3 := make(color.Palette, 1)
	p3[0] = r
	show("make", p3[0])
	im.Palette[0] = r
	show("impal", im.At(0, 0))
	fmt.Println(im.At(0, 0) == color.Color(r), p.Index(r), im.At(0, 0) == r)
	switch v := im.At(0, 0).(type) {
	case *color.RGBA:
		fmt.Println("ptr", v.R)
	case color.RGBA:
		fmt.Println("val", v.R)
	}
	r.R = 99
	show("copied", p[0])
}
