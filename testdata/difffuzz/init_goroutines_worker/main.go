// An initializer gives work to a goroutine that ran before it and waits for
// the result. The work uses the package being initialized, so that
// goroutine must not wait for the initializer.
package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_worker/closure"
	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_worker/method"
	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_worker/pool"
)

func main() {
	fmt.Println(pool.Do(pool.FuncJob(func() string { return "warm" })))
	fmt.Println(closure.Call, closure.Global, closure.Expr, closure.Count())
	fmt.Println(method.Value, method.Bound, method.Count())
}
