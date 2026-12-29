package main

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"image/png"
	"syscall"
	"time"
)

// Values of bound types over an integer or a string work with every operator.
func main() {
	x := base64.CorruptInputError(1)
	fmt.Println(x+0 == x, x+x, x*3, x-5, x/1, x%2, -x, x<<2, x>>1, x&1, x|2, x^3, ^x)
	y := base64.CorruptInputError(1) + 2
	fmt.Println(y == base64.CorruptInputError(3), y > x, x < 2, y >= 3)
	x++
	x += 4
	fmt.Println(int64(x), x == 6, int(x)+1, float64(x))
	fmt.Printf("%T %T %d\n", x+1, -x, x+y)
	n := int64(7)
	z := base64.CorruptInputError(n)
	fmt.Println(z+1 == 8, z == base64.CorruptInputError(n))
	_, err := base64.StdEncoding.DecodeString("a$b=")
	e := err.(base64.CorruptInputError)
	fmt.Println(int64(e+1), e+1 == 2, e < 2, e == x-5, e+z)
	s := []int{1, 2, 3}
	fmt.Println(s[e], s[e:])
	b := hex.InvalidByteError('z')
	fmt.Println(b+1, b == 'z', b > 'a', b<<1, b+200)
	b += 100
	fmt.Println(int(b))
	c := png.BestSpeed
	fmt.Println(c == png.CompressionLevel(-2), c+1, c < 0, png.CompressionLevel(3)*2)
	f := png.FormatError("a")
	fmt.Println(f+"b", f < "b", len(f), f[0], f == "a", string(f)+"c")
	f += "z"
	fmt.Println(f, f+f)
	h := template.HTML("x")
	fmt.Println(h + "y")
	d := time.Duration(n)
	fmt.Println(d+1, d*2, time.March+1, time.Month(n)-1)
	fmt.Println(syscall.Errno(2)+1 == 3, syscall.Errno(n) > 2)
	switch x {
	case 6:
		fmt.Println("six")
	}
	m := map[base64.CorruptInputError]int{x: 1}
	m[6]++
	fmt.Println(m[6], m[x])
	for i := base64.CorruptInputError(0); i < 3; i++ {
		fmt.Print(int64(i), " ")
	}
	fmt.Println(max(x, 2) == x)
}
