# Embedding playbooks

Use this when a Go application, rather than the `minigo` CLI, owns the
process. Deeper design background (Japanese): [docs/ja/minigo-engine.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-engine.md).
Query exact signatures with `go doc`; do not copy API inventories from here.

```sh
go doc github.com/podhmo/minigo
go doc github.com/podhmo/minigo.Engine
go doc github.com/podhmo/minigo.Option
```

## Run one script

Start with:

```go host-fragment
e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
v, err := e.Run(ctx, "./script", "Main")
```

Choose the execution API by what you already have and what you need back:
direct result/error, structured result, package-first staged execution, or
named-file execution. Use `go doc github.com/podhmo/minigo.Engine` for the
current method list.

`NewEngine(startDir)` fixes the module context by walking upward from
`startDir` to the enclosing `go.mod` or `go.work`. Construct the engine in
the owning module. A directory ref owned by a nested module is rejected
rather than retargeting the engine context.

## Run independent scripts repeatedly

Use one engine when shared package state is intended. Use `NewSession` when
a test, preview, or independent execution must not mutate sibling runs.
Sessions share immutable source-derived assets while isolating mutable
execution state. Sessions inherit construction options, including `WithArgs`;
when independent executions need different argv, construct one engine per
execution and share an `AssetCache` explicitly when cache reuse is wanted.

Run overlapping calls, such as those of an HTTP server, on separate
sessions. Concurrent `Engine.Call`s on one engine are not supported: a
package-level `sync.Pool` can fail with `process exited`, and waiting for a
mutex that another call holds can be reported as a deadlock. Create the
session and load the package from it in each goroutine:

```go host-fragment
e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout)) // once

// in each goroutine
s := e.NewSession()
pkg, err := s.Package(ctx, "./script")
if err != nil {
	return
}
v, err := s.Call(ctx, pkg, "Handle", "input")
```

Calls that follow one another can share an engine. Goroutines started inside
one call can share its package state.

Do not treat a session as a process sandbox. Filesystem roots, package
modes, host visibility, and other policy decisions still come from engine
construction options and the host API you expose.

## Expose an application API to scripts

Use `Engine.Bind` when scripts should call application-owned behavior. The
symbol map is explicit because Go cannot enumerate package members at run
time. Use `minigo gen-intrinsics` for a generated exported-member table
when handwriting one is error-prone.

A bound package shadows source for that import path by default. Missing
members fail as missing symbols; they do not fall through to source per
member. This is often the right behavioral boundary, but choose source when
transparency matters more than host behavior.

## Patch or analyze source instead of replacing a package

Use `ReplaceSourceFunc` for tests, previews, or tools that need one source
package-level function substituted while the rest of the source package
continues to interpret normally. Replacement must happen before the target
package state is materialized.

Use `inspect.SourceOf` when the goal is analysis of source behind a binding
rather than execution. Do not use a whole-package `Bind` when only one
source function needs replacement.

## Control inputs, outputs, and policy

Construction options are the ownership boundary. Query exact shapes with
`go doc github.com/podhmo/minigo.Option` and choose by use case:

- capture or display script output → `WithOutput`
- pass script-visible argv → `WithArgs`
- give script file operations a virtual cwd → `WithWorkingDir`
- force source or deny selected imports → `WithPackageModes`
- confine filesystem resolution/access → `WithAllowedRoots`
- filter visible host symbols → `WithHostPolicy`
- select build-constrained files → `WithBuildConfig`
- control initialization timing → `WithInitMode`

Diagnostic options are for debugging and verification, not normal embedding
requirements.

## Choose refs correctly

Directory refs and named-file refs answer different packages:

- directory (`"."`, `"./app"`): the real directory package with siblings
  and build constraints
- named `.go` file: `go run file.go` semantics as a synthetic
  command-line-arguments package
- import path: host-bound answer first when a binding exists, otherwise
  source interpretation

Directory refs are process-cwd relative. Prefer an import-path ref in host
applications and tests when the script belongs to the module; otherwise a
host package test can resolve `./script` relative to the test package rather
than the application root. Do not use a named file when the script depends
on sibling files, and do not use a directory when reproducing named-file
behavior is the point.

## Design values across the host boundary

The boundary is primarily marshal-by-copy. Host functions can use ordinary
Go values through reflective adaptation, but Go reflection cannot create a
script-declared named type. A script `type N int` arrives in host `any` as
its basic representation, and script-declared composite types are
projected.

Design host APIs around:

- builtin scalar/compound values
- host-defined named types
- explicit conversion functions
- small facades that own conversion and validation

For deeper boundary notes read the host boundary and type approximation
sections of [docs/ja/minigo-architecture.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-architecture.md).
