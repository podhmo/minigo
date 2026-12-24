package main

import (
	"example.com/host"
	hf "github.com/podhmo/minigo/integrationtest/hostseqiface"
	// Unused on purpose: interface spelling must resolve only the embedded
	// types it needs, never every import in the file.
	"github.com/podhmo/minigo/testdata/lazyboom"
	"github.com/podhmo/minigo/testdata/lazypin/oddname"
)

type WantsTask interface {
	Run() hf.Task[[]interface{ hf.Base }]
}
type WantsOddTask interface {
	Run() hf.Task[[]interface{ oddpkg.I }]
}
type WantsNext interface {
	Run() hf.Next[interface{ kind() int }]
}
type WantsG interface {
	Run() hf.G[[]interface{ hf.Base }]
}

type Recursive interface{ M() interface{ Recursive } }
type WantsRecursiveTask interface {
	Run() hf.Task[[]interface{ Recursive }]
}

func task(x WantsTask) string       { return "ok" }
func oddTask(x WantsOddTask) string { return "ok" }
func next(x WantsNext) string       { return "ok" }
func generic(x WantsG) string       { return "ok" }
func recursiveTask(x WantsRecursiveTask) string {
	return "ok"
}
func SameTask() string    { return task(host.Task()) }
func SameOddTask() string { return oddTask(host.Task()) }
func WrongNext() string   { return next(host.Next()) }
func WrongG() string      { return generic(host.G()) }
func WrongRecursiveTask() string {
	return recursiveTask(host.Task())
}
