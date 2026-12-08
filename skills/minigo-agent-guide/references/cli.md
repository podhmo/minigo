# minigo CLI

Use `minigo help` and `minigo help <topic>` as the command reference. This
file explains selection and pitfalls; it is not a command inventory.

Canonical Japanese background: `docs/ja/minigo-engine.md`,
`docs/ja/minigo-architecture.md`, README.

## Command selection

- `minigo run` — execute one function in a package or named file list
- `minigo test` — run internal script tests using minigo's test runner
- `minigo repl` — interactive exploration and completion
- `minigo vet` — statically report calls to unregistered stub intrinsics
  and selected performance hints
- `minigo gen-intrinsics` — generate host-binding tables for exported Go
  package members

The shorthand `minigo <ref> [Func]` is `run`. For exact flags use help:

```sh
minigo help
minigo help run
minigo help test
minigo help examples
minigo help env
```

## Script arguments

Arguments after `--` belong to the script:

```sh
minigo run ./tool Main -- -verbose input.txt
```

Without `--`, tokens are parsed as minigo's own positional arguments or
flags. This distinction is especially important for executable scripts:

```go
///usr/bin/env minigo "$0" -- "$@"; exit
package main
```

The first line is a Go comment but a shell fallback can execute it. Keep
the `--` in that line.

## run refs

- `minigo run ./pkg` treats `./pkg` as a real package directory.
- `minigo run file.go` keeps `go run file.go` named-file semantics.
- `minigo run ./pkg Main` and `minigo run ./pkg --entry Main` select the
  entry function.

Directory refs cannot cross into a nested module. Run from the nested
module (`cd nested && minigo run .`) or treat it as a dependency.

Useful flags:

- `--src pkg,...` forces source interpretation for selected imports
- `--deny pkg,...` makes imports fail explicitly
- `--tags tag,...` affects build-constrained file selection
- profiling flags are documented in `minigo help run` and `minigo help env`

## test

`minigo test [dir]` discovers internal `*_test.go` `TestXxx(*testing.T)`
functions and reports in a `go test`-like shape. It intentionally does not
implement the full `go test` surface. Use `minigo help test` for current
flags rather than assuming support for external test packages, fuzzing,
examples, or full `testing.T` behavior.

The Go-embedding counterpart is `x/testkit`; query it with go doc when
embedding script tests in an application.

## REPL discovery

`minigo repl` is useful for inventory questions because it operates on the
live session. Inside it:

- `:help` lists commands
- `:ls [ref]` lists top-level declarations visible to minigo
- `:doc <pkg>[.<sym>]` delegates to Go documentation
- `:comp <text>` prints completion candidates
- `:imports` / `:importers` explore package relations
- `:dump <expr>` prints a Go-syntax value representation

`:doc` can describe Go package members that a minigo host binding does not
actually expose. Use `:ls` for what the current minigo session provides.

## vet and generated bindings

Use `minigo vet` when a script or DSL relies on declarations whose bodies
are `panic("minigo intrinsic")`. It reports calls not registered as special
forms or bindings. It is not yet a general deep trap enumerator.

Use `gen-intrinsics` when hand-writing a large host package table would be
error-prone. Generated files are inputs to embedding code; they do not make
Go able to enumerate arbitrary members at run time by itself.
