---
name: minigo-agent-guide
description: Use when writing, running, embedding, or debugging Go scripts with minigo, using the `minigo` CLI (`run`/`test`/`repl`/`vet`/`gen-intrinsics`), embedding `github.com/podhmo/minigo` Engine APIs (`NewEngine`, `Run`, `Call`, `Bind`, `ReplaceSourceFunc`, `NewSession`), using `inspect` or special forms, or diagnosing minigo traps and host/source boundary mismatches — even when minigo is only implied by these APIs, examples, or commands.
---

# minigo Agent Guide

minigo is an embeddable interpreter for a large subset of Go. It accepts
ordinary, editor-friendly Go source, lazily compiles functions to bytecode,
and executes them on a stack VM. It is not a complete replacement for the
Go toolchain: unsupported constructs compile to traps that fail only when
execution reaches them.

Your training data may contain little or no current minigo-specific fact.
Do not invent API shape or semantics. Read this guide first, use `go doc`
for exact API signatures, and follow the references only for the task at
hand.

## First workflow

1. **Classify the task.** Are you using the CLI, embedding the engine in
   Go, writing a script-facing tool with `inspect` or special forms, or
   changing the minigo repository itself?
2. **Use query commands for inventories.** Exact exported API shape lives
   in Go doc, not in this guide:
   - `go doc github.com/podhmo/minigo`
   - `go doc -all github.com/podhmo/minigo`
   - `go doc github.com/podhmo/minigo.Engine`
   - `go doc github.com/podhmo/minigo/inspect` for the repository copy of
     the script-facing inspect declarations
   - `minigo help`, `minigo help <topic>`, and REPL `:help`
3. **Read one reference for depth.** See the routing table near the end.
   Do not read every reference up front.
4. **Make the smallest experiment.** Use a small script or host program
   and observe whether the failure is a script panic, an interpreter trap,
   or host-side Go error.
5. **Preserve the trap distinction.** A valid Go program can load even
   when minigo cannot execute every construct. The unsupported part traps
   only if reached. Do not report that a program "does not compile" merely
   because a later execution path traps.

## Mental model

- **Packages are lazy.** minigo locates and indexes imports on demand;
  package initialization and function compilation happen when execution
  needs them.
- **A bound package and source package are different answers.** A host
  binding (`Engine.Bind` or a built-in stdlib intrinsic) shadows source for
  the same import path by default. Source behind it can still be inspected
  with `SourceOf` or forced for execution with package modes / CLI `--src`.
- **The module context is fixed at engine creation.** `NewEngine(startDir)`
  walks up to the enclosing `go.mod` or `go.work`; run commands from inside
  the target module. Directory refs owned by a nested module are rejected.
- **Directory refs and file refs intentionally differ.** A directory means
  the real package with build constraints and siblings. Named `.go` files
  keep `go run file.go` semantics as a command-line-arguments package.
- **Host exchange is mostly by value.** Go values cross through reflective
  conversion and wrappers. A host function receiving `any` cannot see a
  named type declared only inside the script as that Go type.
- **Special forms receive syntax, not evaluated arguments.** They are for
  DSL/tooling boundaries such as `define.Convert`, not ordinary function
  calls.
- **Speed is not the pitch.** minigo wins by avoiding build/setup cost and
  allowing partial execution. Long computation belongs in compiled Go.

## Fast task playbooks

### Run a script with the CLI

Start with:

```sh
minigo run ./script
minigo run ./script Main -- arg1 arg2
minigo run file.go
```

Use `minigo help run` before guessing flags. Important distinctions:

- arguments after `--` become the script's `os.Args[1:]`
- `--entry F` is an alternative to the positional function name
- `--src pkg` forces selected imports to be interpreted from source
- `--deny pkg` makes selected imports fail clearly
- `--tags tag` affects directory package file selection

For a shell-executable script use the documented prologue with `--`:

```go
///usr/bin/env minigo "$0" -- "$@"; exit
package main
```

See [references/cli.md](references/cli.md).

### Embed minigo in a Go application

Start from the package doc pattern:

```go
e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
v, err := e.Run(ctx, "./script", "Main")
```

Then use `go doc` for exact signatures:

```sh
go doc github.com/podhmo/minigo.Engine
go doc github.com/podhmo/minigo.Option
```

Choose the API by lifetime and mutation needs:

- `Run` / `RunResult` / `Call` for execution
- `Package` for loading without initialization
- `Bind` for host-provided package implementations
- `ReplaceSourceFunc` for replacing a source package-level function before
  initialization
- `NewSession` for isolated mutable execution state while sharing immutable
  source-derived assets
- `WithPackageModes` for forcing source, denying paths, or keeping the
  default bound-first behavior

See [references/embedding.md](references/embedding.md).

### Inspect Go source from a script or tool

Scripts normally import `minigo.dev/inspect`; in this repository the same
declarations are inspected with:

```sh
go doc github.com/podhmo/minigo/inspect
go doc -all github.com/podhmo/minigo/inspect
```

Do not assume bound packages have syntax or bodies. A host-bound package has
no source index; inspect synthesizes host-shaped declarations where useful,
while AST/body/spec-style access traps. Use `SourceOf` when the source
behind a bound package is the object of analysis.

Prefer `Lookup*` functions when absence is expected. Trap-style functions
are convenient only when absence should abort the script.

See [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md).

### Diagnose a trap or boundary failure

First classify what happened:

- **script panic**: the script itself panicked; compare with compiled Go
- **runtime trap**: execution reached an unsupported or unresolved part of
  minigo
- **host Go error**: a host function or binding returned/raised an error
- **policy failure**: `--deny`, `ModeDeny`, allowed roots, or host policy
  intentionally rejected the operation

Then choose the next action:

- missing host member → bind it, use `gen-intrinsics`, or try `--src`
- source interpretation hits `unsafe`/cgo/runtime internals → prefer a host
  binding; do not expect arbitrary Go runtime internals to interpret
- nested module ref rejected → run inside the owning module
- need syntax behind a bound stdlib package → use `inspect.SourceOf` rather
  than changing execution mode blindly

See [references/traps-and-boundaries.md](references/traps-and-boundaries.md).

## Common agent mistakes

### Treating minigo as either "just Go" or "a different language"

Wrong both ways. Scripts are valid Go and ordinary Go tooling can edit
them, but execution is an approximation. Check current behavior instead of
assuming full Go semantics.

### Assuming a trap means the whole program failed to load

A trap is attached to the unsupported execution path. Other functions can
still run. Reduce the repro to the function actually reached before editing.

### Assuming a bound package is its source

`fmt`, `strings`, `os`, and other stdlib packages may be answered by host
intrinsics. They can expose fewer symbols than the real Go package, and
they do not provide source bodies to inspect. Use `BoundPackages`,
`BoundSymbols`, `SourceOf`, or `--src` according to the task.

### Copying API inventories into prompts or docs

Inventories rot. Query them:

```sh
go doc github.com/podhmo/minigo
go doc -all github.com/podhmo/minigo
go doc github.com/podhmo/minigo/inspect
minigo help
```

If `go doc` cannot answer because the binding exposes fewer symbols or the
semantic distinction is not in the type signature, use the references.

### Passing a script-declared named type into host `any` and expecting Go reflection to see it

Go cannot mint a new named type at run time. A script `type N int` reaches
a host `any` parameter as its basic representation, and a script struct is
projected rather than becoming a real reflected struct type. Write host
boundaries around basic types, bound host types, or explicit conversion.

### Using special forms as a general extension mechanism

Special forms are a syntax-preserving host boundary. They are appropriate
when a tool needs the call AST (for example conversion definitions or task
metadata), not as a substitute for normal function evaluation.

## Toolchain and query commands

Use these before copying facts from memory:

```sh
minigo help                 # command overview plus examples/env topics
minigo help run             # exact CLI flags and contract
minigo repl                 # then :help, :ls, :doc, :comp
go doc github.com/podhmo/minigo
go doc -all github.com/podhmo/minigo
go doc github.com/podhmo/minigo.Engine
go doc github.com/podhmo/minigo/inspect
```

Inside the REPL, `:doc` deliberately delegates to the Go toolchain's docs;
it may describe more than a bound minigo package actually exposes. Use
`:ls` for what the current minigo session can provide.

## References: load on demand

| Task | Read |
| --- | --- |
| CLI execution, script args, tests, REPL, vet, generated bindings | [references/cli.md](references/cli.md) |
| Embedding Engine APIs, sessions, host bindings, replacement | [references/embedding.md](references/embedding.md) |
| `inspect`, stub intrinsics, quoted Go / special forms | [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md) |
| Traps, unsupported Go, host/source mismatch, failure classification | [references/traps-and-boundaries.md](references/traps-and-boundaries.md) |
| Choosing or adapting an example | [references/examples.md](references/examples.md) |

Japanese canonical design docs:

- positioning: `docs/ja/minigo-positioning.md`
- architecture: `docs/ja/minigo-architecture.md`
- Engine API guide: `docs/ja/minigo-engine.md`
- inspect guide: `docs/ja/inspect-api.md`

This skill is for minigo users. Repository development workflows live in
`skills/todo-md`, `skills/difffuzz`, `skills/casefuzz`, and
`skills/realworld`.
