// unicode.Version in a constant expression.
package main

import (
	"fmt"
	"unicode"
)

const u16 = unicode.Version >= "16.0.0"

func main() {
	v := unicode.Version
	fmt.Println(u16, v >= "9", unicode.Version+"x", len(unicode.Version))
	const w = unicode.Version + "z"
	fmt.Println(w)
	switch unicode.Version {
	case "15.0.0", "17.0.0":
		fmt.Println("known")
	}
}
