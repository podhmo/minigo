// Package method hands the worker a value whose method pool calls.
package method

import "github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_worker/pool"

type T struct{ s string }

func (t T) Run() string {
	count++
	return t.s + suffix
}

const suffix = "!"

var count int

var (
	Value = pool.Do(T{"value"})
	Bound = pool.Do(pool.FuncJob(T{"bound"}.Run))
)

func Count() int { return count }
