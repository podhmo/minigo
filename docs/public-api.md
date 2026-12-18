# Public API boundary

This document records the intended public contract for v0.1.0. Package
location alone does not define stability: the support API below is public,
while interpreter implementation packages live under `internal/`.

Until v0.1.0 is tagged every API may still change. After the tag, only the
surfaces listed as stable or experimental public below are compatibility
contract; implementation surfaces may change or move into `internal/` without a
migration promise.

## Product API

These are the main entry points for embedding and using minigo:

- `github.com/podhmo/minigo` — engine construction, execution, sessions,
  binding, replacement, vet results, and script profiling.
- `github.com/podhmo/minigo/inspect` — source and package introspection.
- `github.com/podhmo/minigo/repl` — embeddable interactive sessions and their
  completion surface.

## Support API

These packages support the product APIs or source-oriented tools built around
minigo:

- `github.com/podhmo/minigo/runtime` — the host exchange and advanced
  embedding contract: script values and containers, copy/reference operations,
  errors and traps, special forms, `VMCaller`, `BuiltinFunc`, `Task`, and the
  package/type read model needed by those APIs.
- `github.com/podhmo/minigo/special` — value-free special-form identity and
  quoted-call syntax.
- `github.com/podhmo/minigo/resolve` — module/package resolution and build
  configuration.
- `github.com/podhmo/minigo/syntax` — parsing and source-shape helpers.
- `github.com/podhmo/minigo/pkg/astwalk`,
  `github.com/podhmo/minigo/pkg/gentest`,
  `github.com/podhmo/minigo/pkg/locator`, and
  `github.com/podhmo/minigo/pkg/modulewalk` — source tooling support.

`runtime` is a facade over `internal/runtime`. Type aliases preserve script
value identity, but the facade exports only the stable subset above plus the
opaque `CompiledChunk`, `PackageIndex`, and `IndexedDecl` handles needed where
a read model or wiring seam mentions implementation state. Lifecycle mutation,
compiler/VM type inference, caches, spelling, array-length folding, and the
concrete bytecode/index representations stay in `internal/`.

## Script-visible API

Scripts import these real module paths so `gopls`, `go doc`, and minigo resolve
the same spelling:

- `github.com/podhmo/minigo/host`
- `github.com/podhmo/minigo/inspect`
- `github.com/podhmo/minigo/pkg/importmanager`
- `github.com/podhmo/minigo/x/storybook/fixture`

A script-visible path must not move under `internal/` without changing the
script contract.

## Experimental public API

`x/` packages are public but experimental:

- `github.com/podhmo/minigo/x/testkit`
- `github.com/podhmo/minigo/x/storybook`
- `github.com/podhmo/minigo/x/storybook/fixture`

They are supported use cases with consumers, but their compatibility promise is
weaker than the product and support APIs.

## Implementation API

Everything under `github.com/podhmo/minigo/internal/` is implementation.

`bytecode`, `vm`, and `index` are implementation packages under
`github.com/podhmo/minigo/internal/`. Public runtime and inspect signatures
use runtime-owned opaque handles instead of exposing those concrete types.

Names explicitly marked internal, such as `Engine.InternalReplHooks`, are not
part of the public contract even when Go visibility rules require them to be
exported for another package in this module. Embedded REPL users should use
`repl.New`; the hooks are the REPL frontend's unstable implementation seam.
