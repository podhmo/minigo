// Storing nil through the address of a host package's variable.
package main

import (
	"fmt"
	"net/http"
	"os"
)

func set[T any](p *T, v T) { *p = v }

func main() {
	set(&http.DefaultClient, nil)
	fmt.Println(http.DefaultClient == nil)
	p := &os.Stdout
	fmt.Println(*p == os.Stdout)
	var q **os.File = &os.Stderr
	fmt.Println(*q == os.Stderr)
}
