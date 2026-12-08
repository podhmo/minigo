# Traps, unsupported Go, and host/source boundaries

Canonical Japanese guides: `docs/ja/minigo-architecture.md` and README's
"Currently unsupported" section.

## Trap contract

minigo's compiler is deliberately total for syntactically valid Go. When it
meets a construct it cannot execute, it emits a trap instead of rejecting
the whole program. The failure happens only if execution reaches that path.

Therefore:

- loading or indexing succeeding does not mean every function can execute
- a trap is positioned at the unsupported execution path
- unrelated functions can still run
- "valid Go but unsupported by minigo" is different from invalid Go

When reporting a bug, reduce input to the reached function and preserve the
exact trap text and position.

## Failure classification

Classify before fixing:

| Observation | Likely class | First action |
| --- | --- | --- |
| script calls `panic` or hits its own bug | script panic | compare behavior with compiled Go |
| `runtime trap:` from an unimplemented construct | interpreter limitation | reduce repro; use difffuzz/casefuzz if changing minigo |
| undefined or missing member in a host-bound package | binding gap | use `gen-intrinsics`, explicit `Bind`, or force source |
| trap in `unsafe`, cgo, runtime internals | architectural boundary | prefer host binding; do not assume source execution is possible |
| denied import or root outside policy | intentional policy failure | adjust `--deny`, `ModeDeny`, allowed roots, or host policy |
| nested module directory rejected | resolver contract | run from inside the owning module |

## Host-bound versus source packages

Bound packages are real host implementations. They are faster and more
capable in some directions, but they are not transparent source packages.

Consequences:

- missing members do not automatically fall through to source
- source declarations and bodies are unavailable through ordinary import
  loading
- host values have Go runtime identity, while script-declared named types do
  not survive as new reflected types across `any`
- a forced-source package may hit unsupported implementation details even if
  the public API is ordinary Go

Choose deliberately:

- use host binding for behavior and speed
- use source interpretation for script-level transparency and patching
- use `inspect.SourceOf` when the goal is analysis rather than execution
- use `ReplaceSourceFunc` when only one source function needs substitution

## Common unsupported or approximate areas

Current boundaries include, but are not limited to:

- cgo / `import "C"`
- `unsafe.Pointer` reinterpretation and runtime-internal tricks
- complete fidelity of Go concurrency behavior
- host reflection seeing script-declared named types as real Go types

The exact current boundary is in README and `docs/ja`; do not copy a growing
inventory here. For an observed failure, verify with the current checkout.

## Next-action hints

When editing error text or helping a user, prefer actionable next steps over
large explanations:

- missing host symbol → "bind it, generate bindings, or force source"
- unsupported source implementation → "bind the host package or avoid that path"
- nested module → "run inside the module owning the ref"
- need source behind binding → "use inspect.SourceOf or ModeSource"
- script argument confusion → "put script args after --"

The current implementation direction is next-action hints plus documentation
links. Do not invent an error-code taxonomy or `minigo explain` command for
this work unless issue #1503 is explicitly reopened for that design.
