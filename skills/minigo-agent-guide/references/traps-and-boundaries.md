# Failure triage by use case

Use this after minigo is already part of the task and something failed. The
goal is to choose the next action, not to explain minigo in the abstract.
Canonical Japanese background: [docs/ja/minigo-architecture.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-architecture.md)
and the README's [Currently unsupported](https://github.com/podhmo/minigo/blob/main/README.md#currently-unsupported)
section.

## First rule

`runtime trap:` means execution reached an unsupported or unresolved path.
It does not mean the whole program was rejected as invalid Go. Reduce the
repro to the reached function and preserve the exact trap text and position.

Classify the failure before editing:

| Observation | Class | First action |
| --- | --- | --- |
| script calls `panic` or hits its own bug | script panic | compare with compiled Go |
| `runtime trap:` | interpreter limitation or unresolved path | reduce to the reached function |
| host function returns an error or panics | host boundary failure | inspect the host implementation and marshaled values |
| `--deny`, package mode, root, or host policy rejects the operation | intentional policy failure | adjust policy deliberately |
| nested module directory rejected | resolver contract | run inside the owning module |

An intentional unsupported example such as cgo must fail loudly rather than
being treated as a script panic:

```go unsupported want=cgo
package main

import "C"

func Main() {}
```

## CLI script execution

| Situation | Next action |
| --- | --- |
| script arguments were interpreted as minigo flags | put script arguments after `--`; see `minigo help run` |
| executable script does not receive arguments correctly | use the prologue documented in `minigo help run` and keep its `--` |
| directory ref crosses into a nested module | run from inside that module or treat it as a dependency |
| missing member in a stdlib/host-bound package | first check whether real Go has that member (`go vet` / `go doc`); if it does but the binding does not, bind it, generate bindings with `gen-intrinsics`, or retry that import with `--src` |
| forced source reaches `unsafe`, cgo, or runtime internals | prefer the host binding or avoid that path |

## Embedded scripting

| Situation | Next action |
| --- | --- |
| application-specific API is missing in the script | expose it explicitly with `Engine.Bind`; the CLI cannot invent application bindings |
| a bound package is incomplete | add the member, generate the table, or use `ModeSource` for that import when source execution is acceptable |
| one run contaminates the next run | use `NewSession` for independent mutable execution state; use separate engines when each run also needs different `WithArgs` |
| output is missing | set `WithOutput`; the default is not the host stdout |
| script file access or cwd differs from the host process | use `WithWorkingDir` / `WithAllowedRoots` rather than changing process-wide cwd |
| host `any` does not preserve a script-declared named type | redesign the boundary around builtin values, host-defined types, or explicit conversion functions |

## Source analysis and generation tools

| Situation | Next action |
| --- | --- |
| `inspect` sees only host-shaped declarations | the package is bound; use `SourceOf` when the source behind the binding is the object of analysis |
| syntax or body access fails for a bound package | expected boundary; load source explicitly instead of treating the binding as transparent source |
| absence is ordinary input | use lookup-style inspect APIs rather than trap-style APIs |
| a generation tool only needs declarations | consider lazy initialization; do not run package init side effects accidentally |
| source behind stdlib hits unsupported implementation details | analyze source with `inspect`, do not force execution through that implementation |

## DSLs and special forms

| Situation | Next action |
| --- | --- |
| handler receives unevaluated syntax | expected special-form semantics; use it only because the call syntax is data |
| ordinary function behavior is needed | do not register a special form; bind or implement a normal function |
| `panic("minigo intrinsic")` appears | the stub is not registered or the wrong execution path ran; use `minigo vet` for static registration checks |
| arguments need normal Go evaluation | evaluate explicitly in the handler design or do not use a special form |

## Script tests

| Situation | Next action |
| --- | --- |
| CLI test surface differs from `go test` | read `minigo help test`; external test packages, fuzzing, examples, and parts of `testing.T` are intentionally limited |
| tests need application bindings or replacements | use `x/testkit` from the embedding application rather than the plain CLI |
| tests share state unexpectedly | isolate with sessions or the test runner's isolation option when appropriate |

## Choose host or source deliberately

| Use case | Usually choose |
| --- | --- |
| behavior, speed, OS integration, unsafe/cgo-backed implementation | host binding |
| script-visible source, patching, analysis, generation | source interpretation or `inspect.SourceOf` |
| replacing one function for a test or preview | `ReplaceSourceFunc` |
| public API behavior without depending on implementation internals | host binding around the public API |
| partial execution of user/project code | source interpretation, accepting traps on unsupported reached paths |

The exact unsupported surface changes. Do not copy a growing inventory here;
verify the current checkout when a specific construct matters.

## Error-message work in this repository

The current implementation direction is next-action hints plus documentation
links. Do not invent an error-code taxonomy or `minigo explain` command for
this work unless issue #1503 is explicitly reopened for that design.
