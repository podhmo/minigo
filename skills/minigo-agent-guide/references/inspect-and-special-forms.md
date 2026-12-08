# inspect, stub intrinsics, and special forms

Canonical Japanese guides: `docs/ja/inspect-api.md` and
`docs/ja/minigo-architecture.md`.

## inspect query rule

Scripts normally import:

```go
import "minigo.dev/inspect"
```

In the minigo repository, read the same declarations with:

```sh
go doc github.com/podhmo/minigo/inspect
go doc -all github.com/podhmo/minigo/inspect
```

The script import path and repository documentation path differ because the
script-facing package is an intrinsic/stub boundary. Do not treat this as a
missing module when `go doc minigo.dev/inspect` fails outside the module.

## The two package worlds

`inspect` can see two different kinds of package answer:

- **bound package**: host values registered for an import path. It has no
  source index. Declaration views may be host-shaped and syntax/body access
  is unavailable.
- **source package**: Go source parsed and indexed by minigo. Declarations,
  type expressions, syntax, and files are the useful surface.

A bound package shadows source for normal imports by default. If the task
is analysis of source behind a bound stdlib package, use `SourceOf` rather
than `PackageOf`. `BoundOf` answers whether a binding exists without loading
source.

## Trap-style and lookup-style functions

Many operations have two forms:

- `PackageOf`, `SourceOf`, `DirOf`, `FileOf`, `Symbol` — trap when the
  object cannot be found
- `LookupPackageOf`, `LookupSourceOf`, `LookupDirOf`, `LookupFileOf`,
  `LookupSymbol` — return nil for ordinary absence

Use lookup-style when absence is a valid input state. Trap-style is concise
only when absence means the script cannot continue. Traps are not ordinary
recoverable script errors; defensive control flow should use lookup-style.

Other failures are not ordinary absence. A path that exists but cannot be
loaded, a denied path, or a corrupt package can still error or trap even in
lookup-style APIs.

## Declarations versus type expressions

A declaration (`Decl`) is the named object: package-level func, type, var,
or const. A `TypeExpr` is a spelling of a type such as `*T`,
`[]map[string]T`, or a function signature.

Typical movement:

- declaration → type expression: `Def`, `DeclType`, `Signature`,
  `Initializer`
- type expression → referenced declarations: named-type resolution helpers
  documented by `go doc -all`

Do not assume these are interchangeable. A declaration tells you where and
how something was declared; a type expression tells you how a type was
spelled at a particular use site.

## What inspect is good at

- enumerating packages and files without `go list`
- reading declarations, docs, positions, imports, fields, methods, and type
  spellings
- scanning source in incomplete or partially broken module environments
- supporting sync/generation tools where build cost dominates

It is not `go/types`. It does not provide complete type checking, and host
source execution can still trap on unsupported runtime internals.

## Stub intrinsics

The script-facing inspect package uses the same pattern as other minigo
DSL/host boundaries: declarations are valid Go for editors and tooling,
while their bodies are placeholders such as `panic("minigo intrinsic")`.
At run time minigo intercepts the symbol and supplies the implementation.

Consequences:

- The source file is documentation and typing surface, not implementation.
- `minigo vet` can detect calls to stub declarations that have no registered
  implementation.
- Do not execute these functions in compiled Go expecting real behavior.

## Special forms / quoted Go

A special form is registered by symbol identity. When a script calls that
symbol, the host handler receives the call syntax rather than only the
evaluated arguments.

This is the right tool when the call itself is data:

- conversion definitions (`define.Convert`, `define.Rule`)
- task metadata and orchestration declarations
- generator directives whose arguments need interpretation as syntax

It is the wrong tool for ordinary functions. A special form intentionally
changes evaluation semantics, so using it casually makes code impossible to
reason about as Go.

Typical handler capabilities include quoting syntax back to source,
evaluating selected expressions in the caller's environment, resolving
symbols/types, and invoking values. Exact API shape belongs to `go doc` of
`runtime.SpecialContext` and related types.

## Examples to read before designing

- `examples/convert-define` — special-form DSL for conversion generation
- `examples/task-run` — interpreted task definitions and host intrinsics
- `examples/extract-schema` — inspect-driven package walker written as a
  minigo script
- `examples/gen-sync` — inspect scan plus managed source edits

Read `examples/README.md` first for the use-case map.
