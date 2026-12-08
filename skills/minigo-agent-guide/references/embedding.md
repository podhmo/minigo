# Embedding minigo in Go

Canonical Japanese guide: `docs/ja/minigo-engine.md`. Use this file for
orientation; use `go doc` for exact signatures.

## Start here

```go
e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
v, err := e.Run(ctx, "./script", "Main")
```

`NewEngine(startDir)` fixes the module context by walking upward from
`startDir` to the nearest `go.mod` or `go.work`. Do not create one engine
in a parent module and expect directory refs inside nested modules to use
the nested module graph; those refs are rejected. Create the engine inside
the owning module instead.

Useful query commands:

```sh
go doc github.com/podhmo/minigo
go doc github.com/podhmo/minigo.Engine
go doc github.com/podhmo/minigo.Option
go doc github.com/podhmo/minigo.Result
```

## Ref forms

`Engine.Package`, `Run`, and related APIs accept three broad ref shapes:

- import path (`"strings"`, `"github.com/x/y"`) — answered by a host-bound
  package when one exists, otherwise by source interpretation
- directory (`"."`, `"./app"`, `"/abs/dir"`) — the real directory package,
  including sibling files subject to build constraints
- named `.go` file (`"main.go"`) — `go run file.go` semantics: a synthetic
  command-line-arguments package, not the full sibling package

Directory and file forms are not interchangeable. A directory ref applies
build constraints; a named file keeps the Go command's named-file behavior.

## Execution APIs

Use `go doc` before writing code. The usual selection is:

- `Run(ctx, ref, fnName, args...)` when you need the unwrapped result or
  error directly
- `RunResult` when you want the structured result wrapper
- `Package` when the task is inspection or staged execution; loading alone
  does not initialize the package
- `Call` when you already hold a `*runtime.Package`
- `RunFile` / `RunFiles` for named-file semantics
- `EvalExpr` only for specialized tooling that already has syntax context

Package initialization is lazy but observable. `GoCompatibleInit` is the
default and runs initialization when execution touches package members.
`LazyInit` is opt-in for tools that need declarations without running var
or init side effects.

## Engine options that matter most

Query exact docs with `go doc github.com/podhmo/minigo.Option`.

- `WithOutput(w)` — script output destination. The default discards output,
  so embedding applications usually need this.
- `WithArgs(argv)` — script-visible `os.Args`.
- `WithWorkingDir(dir)` — virtual cwd for script file operations without
  changing the host process cwd.
- `WithPackageModes(map[string]PackageMode)` — per-import behavior:
  automatic, forced source, or deny.
- `WithAllowedRoots(roots...)` — filesystem sandboxing for resolution and
  script file access.
- `WithHostPolicy(allow)` — filter visible host-bound symbols.
- `WithBuildConfig(cfg)` — GOOS/GOARCH/build tags for file selection.
- `WithInitMode(mode)` — initialization timing.

Diagnostic options (`WithStrictLazyCompile`, `WithBytecodeVerify`,
`WithAssetAudit`, script profiling) are debugging/verification modes, not
normal embedding requirements.

## Host bindings

`Engine.Bind(importPath, symbols, opts...)` registers host values as a
package. A bound package shadows source for real imports by default. The
map is explicit because Go cannot enumerate package members at run time.
Functions are wrapped as host functions; other values are converted.

Use `minigo gen-intrinsics -output <dir> <pkg>` when you want a generated
exported-member table. Use `BindAs(name)` when the package's declared name
does not match the final import path element.

A binding can be the right answer even when incomplete: it makes the host
implementation fast and real, but it also means missing members fail as
missing symbols rather than falling through to source per member. If a task
needs source syntax, use `SourceOf`; if it needs execution from source, use
`ModeSource` or CLI `--src`.

## Replacing source functions

`ReplaceSourceFunc(ctx, ref, name, replacement)` substitutes a source
package-level function before initialization. Use it for tests, previews,
or tools that need a controlled implementation without binding the whole
package. It is different from `Bind`:

- `Bind` replaces the package answer for an import path
- `ReplaceSourceFunc` edits one function inside a source package while the
  rest of that source package still interprets normally

Timing matters: replacement must happen before the target package state is
materialized.

## Sessions and ownership

An `Engine` is long-lived and caches execution state. `NewSession` creates
isolated mutable execution state while sharing immutable source-derived
assets such as indexes and file caches.

Use one engine when shared package state is intended. Use sessions when a
test, preview, or independent execution must not mutate siblings. Do not
assume a session is a process sandbox: resource policy still comes from the
construction options and host capabilities.

## Host/script value boundary

The boundary is primarily marshal-by-copy. Host functions can accept and
return ordinary Go values through reflective adaptation, but Go reflection
cannot create a script-declared named type. A script `type N int` arrives
in host `any` as its basic representation, and script-declared composite
types are projected. Write host boundaries around:

- builtin scalar/compound values
- host-defined named types
- explicit conversion functions
- small facades that own the conversion

For the canonical boundary notes read `docs/ja/minigo-architecture.md`
sections on host boundary and type approximation.
