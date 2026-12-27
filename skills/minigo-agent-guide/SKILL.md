---
name: minigo-agent-guide
description: Use when using minigo or embedding it in a Go application.
---

# minigo Agent Guide

Use this after a task has already chosen minigo. The guide is a use-case
router, not an introduction to whether minigo should be adopted. Exact API
shape is always answered by `go doc`, `minigo help`, or the live REPL.

## Choose the use case first

| Use case | First action | Depth reference |
| --- | --- | --- |
| Run a script or task with the CLI | `minigo help` and `minigo help run` | [references/cli.md](references/cli.md) |
| Embed script execution in a Go application | the embedding playbook below | [references/embedding.md](references/embedding.md) |
| Look up Go declarations, their uses or implementations by name | `minigo help inspect`; it is complete, so no reference is needed | — |
| Analyze, generate, or synchronize Go source | query `inspect` docs, then copy the smallest example shape | [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md) |
| Define a Go-syntax DSL or declarations consumed as data | use a special form only when call syntax itself is the data | [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md) |
| Run script tests | `minigo help test` for CLI use; `go doc github.com/podhmo/minigo/x/testkit` for embedding | [references/cli.md](references/cli.md) and [references/embedding.md](references/embedding.md) |
| Pick an existing implementation shape | read [examples/README.md](https://github.com/podhmo/minigo/blob/main/examples/README.md) before copying code | [references/examples.md](references/examples.md) |
| Diagnose a failure | classify by use case and symptom before changing code | [references/traps-and-boundaries.md](references/traps-and-boundaries.md) |

## Working rules

1. **Do not memorize inventories.** Query the installation in use:
   - `go doc github.com/podhmo/minigo`
   - `go doc -all github.com/podhmo/minigo`
   - `go doc github.com/podhmo/minigo.Engine`
   - `go doc github.com/podhmo/minigo/inspect` for the script-facing
     inspect declarations
   - `minigo help`, `minigo help <topic>`, `minigo help repl`, and `minigo help discovery`
2. **Read one reference for the selected use case.** Do not read every
   reference up front.
3. **Start from the smallest example.** Prefer adapting the closest example
   over designing a new host/script boundary from memory.
4. **Preserve execution distinctions.** A script panic, a runtime trap, a
   host Go error, and an intentional policy rejection need different fixes.
5. **Use help/cmd output for CLI facts.** Do not copy command inventory into
   notes or generated documentation when `minigo help` can answer it.

## Use-case playbooks

### Run a script with the CLI

Start with:

```sh
minigo run ./script
minigo run ./script Main -- arg1 arg2
minigo run file.go
```

The default entry function is lowercase `main`; pass `Main` explicitly when
the script uses the exported Go-style name.

Then query details instead of guessing:

```sh
minigo help
minigo help run
minigo help test
minigo help repl
minigo help inspect
minigo help discovery
```

Use [references/cli.md](references/cli.md) when the real decision is
whether the CLI owns the process or the application must embed the engine.

### Embed script execution in an application

Start from the package doc pattern:

```go host-fragment
e := minigo.NewEngine(".", minigo.WithOutput(os.Stdout))
v, err := e.Run(ctx, "./script", "Main")
```

Then choose by the application's need:

- one-shot execution → `Run` / `RunResult`
- repeated independent executions → `NewSession`
- application-provided API surface → `Bind`
- generated exported-member table → `minigo gen-intrinsics`
- test/preview replacement of one source function → `ReplaceSourceFunc`
- source instead of a host binding for selected imports → `WithPackageModes`
- controlled output, args, cwd, roots, or host visibility → construction
  options queried with `go doc github.com/podhmo/minigo.Option`

Use [references/embedding.md](references/embedding.md) for the playbooks.

### Analyze, generate, or synchronize Go source

Use `inspect` when the task treats Go source as data: package scans,
schema extraction, generated synchronization, or lightweight analysis where
building the target would dominate the cost.

Scripts normally import `github.com/podhmo/minigo/inspect`; query the
same declarations with:

```sh
go doc github.com/podhmo/minigo/inspect
go doc -all github.com/podhmo/minigo/inspect
```

In script modules, keep a minigo module dependency so `go doc` and gopls
resolve the same real import path.

Operational choices:

- one question about a symbol → the `minigo inspect` command, no script
- uses or implementations across a module, filtered or combined →
  `inspect.SearchIn`, not a loop over `Packages`
- analyzing ordinary source → source package APIs
- analyzing source behind a stdlib/host binding → `SourceOf`
- absence is valid input → lookup-style APIs
- absence should abort the tool → trap-style APIs
- adapting an existing tool shape → start from [examples/extract-schema](https://github.com/podhmo/minigo/tree/main/examples/extract-schema) or
  [examples/gen-sync](https://github.com/podhmo/minigo/tree/main/examples/gen-sync) through [references/examples.md](references/examples.md)

Use [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md).

### Define a Go-syntax DSL

Use a special form only when the call syntax itself is the data, as in
conversion rules, task metadata, or generator declarations. Do not use one
for an ordinary function merely because the host implements it: the handler
receives syntax rather than normally evaluated arguments.

Start from [examples/convert-define](https://github.com/podhmo/minigo/tree/main/examples/convert-define) or [examples/task-run](https://github.com/podhmo/minigo/tree/main/examples/task-run), then read
[references/inspect-and-special-forms.md](references/inspect-and-special-forms.md).

### Test scripts

Use the CLI for internal script tests:

```sh
minigo test ./scriptpkg
minigo test ./...   # every package below the directory
minigo test ./... --changed-since origin/main   # only what a branch affects
```

Use `minigo help test` as the compatibility contract; it intentionally does
not implement the whole `go test` surface. When an embedding application
owns host bindings or replacements, query
`go doc github.com/podhmo/minigo/x/testkit` instead of shelling out by
habit.

### Diagnose a failure

Classify before fixing:

- script panic → compare the script's behavior with compiled Go
- runtime trap → execution reached an unsupported or unresolved path
- host Go error → inspect the host function/binding boundary
- policy rejection → inspect `--deny`, package modes, allowed roots, or
  host policy

Then use [references/traps-and-boundaries.md](references/traps-and-boundaries.md)
to choose the next action for the use case.

## Operational constraints that change design

- **Bound and source packages are different answers.** Host bindings are
  real behavior; source interpretation is transparency. A missing member in
  a bound package does not fall through to source per member.
- **The module context is fixed at engine creation.** Run commands or
  construct engines inside the owning module. Directory refs owned by a
  nested module are rejected.
- **Directory refs and file refs intentionally differ.** Directories mean
  real packages with build constraints; named `.go` files keep `go run
  file.go` semantics.
- **Host exchange is mostly by value.** Go reflection cannot create a
  script-declared named type. Design host APIs around builtin values,
  host-defined types, conversion functions, or small facades.
- **Initialization is observable.** Loading/inspecting declarations is not
  the same as running package initialization. Choose initialization mode
  deliberately in tools.
- **Speed is not the reason to use minigo.** Use it to avoid build/setup
  cost, inspect or execute partially, or embed controlled dynamic behavior.
  Long computation belongs in compiled Go.

## References: load on demand

| Task | Read |
| --- | --- |
| Choosing CLI versus embedding; script-test ownership | [references/cli.md](references/cli.md) |
| Embedding playbooks: execution, sessions, bindings, replacement, policy | [references/embedding.md](references/embedding.md) |
| Source analysis/generation, `inspect`, stub intrinsics, special forms | [references/inspect-and-special-forms.md](references/inspect-and-special-forms.md) |
| Failure triage and host/source choices by use case | [references/traps-and-boundaries.md](references/traps-and-boundaries.md) |
| Choosing or adapting an example | [references/examples.md](references/examples.md) |

Japanese design docs:

- positioning: [docs/ja/minigo-positioning.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-positioning.md)
- architecture: [docs/ja/minigo-architecture.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-architecture.md)
- Engine API guide: [docs/ja/minigo-engine.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-engine.md)
- inspect guide: [docs/ja/inspect-api.md](https://github.com/podhmo/minigo/blob/main/docs/ja/inspect-api.md)
