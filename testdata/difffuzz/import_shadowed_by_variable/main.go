// A variable named like the package its initializer uses, and an assignment
// to a variable of a dot-imported package.
package main

import (
	"fmt"
	"net/url"
	. "os"
	"time"
)

type Box[T any] struct{ V T }

func one() {
	url := url.URL{Host: "a"}
	p := &url
	p.Host = "b"
	fmt.Println(url.Host)
	time := time.Duration(3)
	fmt.Println(time)
	Box := Box[int]{1}
	fmt.Printf("%T %v\n", Box, Box)
}

func two() {
	url := []url.URL{{Host: "a"}}
	url = append(url, url[0])
	fmt.Printf("%T %v\n", url, len(url))
}

func three() {
	var x any = url.URL{Host: "c"}
	url, ok := x.(url.URL)
	fmt.Println(url.Host, ok)
}

func main() {
	one()
	two()
	three()
	Args = []string{"x", "y"}
	fmt.Println(Args)
}
