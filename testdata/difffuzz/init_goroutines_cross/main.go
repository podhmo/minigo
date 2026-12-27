// Two goroutines initialize two packages that reach each other: left
// imports right, and right calls a value left registered. Go runs the
// initializers in order; minigo runs them on first use and must not leave
// each waiting for the other.
package main

import (
	"fmt"
	"sync"

	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_cross/left"
	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_cross/right"
)

func main() {
	var wg sync.WaitGroup
	wg.Go(func() { _ = left.Value })
	wg.Go(func() { _ = right.Value })
	wg.Wait()
	fmt.Println(left.Value, right.Value)
}
