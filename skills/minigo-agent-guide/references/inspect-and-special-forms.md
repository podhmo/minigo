# Source tooling and DSL playbooks

Use this when minigo is being used to analyze Go source, generate or
synchronize code, or evaluate Go-syntax declarations as data. Deeper design background (Japanese): [docs/ja/inspect-api.md](https://github.com/podhmo/minigo/blob/main/docs/ja/inspect-api.md)
and [docs/ja/minigo-architecture.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-architecture.md).

## Analyze a package without building it

Scripts normally import:

```go script
package main

import "github.com/podhmo/minigo/inspect"

func Main() {
	p := inspect.PackageOf("fmt")
	println(len(inspect.Decls(p)) > 0)
}
```

Query the same declarations with:

```sh
go doc github.com/podhmo/minigo/inspect
go doc -all github.com/podhmo/minigo/inspect
```

Keep a minigo module dependency in script modules so `go doc` and gopls
resolve this real import path.

Use `inspect` for package scans, declaration enumeration, schema/schema-like
extraction, lightweight source analysis, and generation tools where build
cost dominates. It is not `go/types` and does not provide complete type
checking.

## Analyze source behind a host binding

A bound package and a source package are different answers:

- bound package: host values registered for an import path; useful behavior,
  but no transparent source body
- source package: parsed/indexed Go source; useful declarations, files,
  syntax, and type spellings

If the task is analysis of source behind a bound stdlib package, use
`SourceOf` rather than treating the bound package as source. `BoundOf` can
answer whether a binding exists without loading source.

## Handle absence deliberately

Many operations have trap-style and lookup-style forms. Use lookup-style
when absence is valid input, such as scanning optional declarations. Use
trap-style only when absence means the tool cannot continue.

Traps are not ordinary recoverable script errors. Other failures are not
ordinary absence either: a path that exists but cannot load, a denied path,
or a corrupt package can still error or trap even in lookup-style APIs.

## Read declarations and type spellings

A declaration (`Decl`) is the named object: package-level func, type, var,
or const. A `TypeExpr` is the spelling of a type at a use site. They are
not interchangeable:

- use declarations for names, positions, docs, imports, fields, methods,
  and initializer relationships
- use type expressions for how a type was spelled at a particular use site

Exact helper names and return shapes belong to `go doc -all`.

## Build a scan/generation/sync tool

Start from the closest example rather than designing cold:

- [examples/extract-schema](https://github.com/podhmo/minigo/tree/main/examples/extract-schema) — inspect-driven package walker implemented as
  a minigo script
- [examples/gen-sync](https://github.com/podhmo/minigo/tree/main/examples/gen-sync) — scan plus managed source edits
- [examples/minigo-generate](https://github.com/podhmo/minigo/tree/main/examples/minigo-generate) — interpreted generate directives

Keep initialization deliberate. A tool that only needs declarations should
not accidentally run package initialization side effects; query the engine
or inspect API documentation for the current lazy/init controls.

## Define a Go-syntax DSL

Use a special form when the call itself is data:

- conversion definitions (`define.Convert`, `define.Rule`)
- task metadata and orchestration declarations
- generator directives whose arguments must be interpreted as syntax

A special-form handler receives call syntax rather than normally evaluated
arguments. That is the reason to use it, and also the reason not to use it
for ordinary functions. If the desired behavior is ordinary evaluation,
bind or implement a normal function instead.

Typical handler capabilities include quoting syntax back to source,
evaluating selected expressions in the caller's environment, resolving
symbols/types, and invoking values. Exact API shape belongs to `go doc` of
`runtime.SpecialContext` and related types.

## Validate stub intrinsics

Script-facing intrinsic packages are valid Go for editors and tooling, but
their bodies are placeholders such as `panic("minigo intrinsic")`. At run
time minigo intercepts registered symbols and supplies the implementation.

Consequences:

- the source file is documentation and typing surface, not implementation
- do not execute these functions in compiled Go expecting real behavior
- use `minigo vet` to detect calls to stub declarations that have no
  registered implementation

Read [examples/convert-define](https://github.com/podhmo/minigo/tree/main/examples/convert-define) and [examples/task-run](https://github.com/podhmo/minigo/tree/main/examples/task-run) before designing a
new DSL boundary.
