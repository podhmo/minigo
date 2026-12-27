// Goroutines that touch a package for the first time see it initialized,
// although minigo initializes it only then. A goroutine the initializer
// itself starts and joins uses the package as far as it got.
package main

import (
	"fmt"
	"math/big"
	"sync"

	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_wait/dep"
)

func main() {
	var wg sync.WaitGroup
	out := make([]string, 6)
	for i := range out {
		wg.Go(func() {
			switch i % 3 {
			case 0:
				out[i] = fmt.Sprint(dep.T{}.Over(20), dep.T{}.Ready())
			case 1:
				out[i] = fmt.Sprint(dep.Over(20), dep.Joined)
			default:
				out[i] = new(big.Int).SetUint64(1<<64 - 1).String()
			}
		})
	}
	wg.Wait()
	for _, s := range out {
		fmt.Println(s)
	}
}
