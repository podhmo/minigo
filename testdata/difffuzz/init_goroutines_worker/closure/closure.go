// Package closure hands the worker functions of its own.
package closure

import "github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_worker/pool"

type T struct{}

func (T) Label() string { return "label" }

var note = "note"
var count int

var (
	Call   = pool.Do(pool.FuncJob(func() string { return T{}.Label() }))
	Global = pool.Do(pool.FuncJob(func() string { count++; return note }))
	Expr   = pool.Do(pool.FuncJob(func() string { return T.Label(T{}) }))
)

func Count() int { return count }
