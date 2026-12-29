package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
)

func main() {
	h := template.HTML("<b>é")
	fmt.Println(len(h), h[0], h[1:2], h == "<b>é", h+"x", h < "z")
	for i, r := range h {
		fmt.Print(i, r, " ")
	}
	fmt.Println()
	fmt.Println(strings.ToUpper(string(h)), []byte(h), []rune(h), string(h[1:]))
	h += "y"
	fmt.Printf("%T %v\n", h, h)
	switch h {
	case "<b>éy":
		fmt.Println("same")
	}
	n := json.Number("1") + "2"
	fmt.Printf("%T %v %v\n", n, n, n[len(n)-1])
	m := map[template.HTML]int{h: 1, "k": 2}
	fmt.Println(m["k"], m["<b>éy"], m[h[:]])
	var x any = h[:1]
	_, ok := x.(template.HTML)
	_, ok2 := x.(string)
	fmt.Println(ok, ok2, min(h, "a"), max(h, "a"))
}
