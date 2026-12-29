# Lazy lifecycle: implicit state machines made explicit

This document extracts the state transitions that the lazy package
loading and initialization machinery implements implicitly, so they can
be reasoned about — and model-checked — as explicit models. The Quint
specification in [spec/lazypkg.qnt](../spec/lazypkg.qnt) is a direct
transcription of the model below.

The machinery lives in three entangled state machines:

1. the **package load/init lifecycle** (`runtime.Package.state`)
2. the **import materialization once** (`runtime.ImportRef`)
3. the **function lazy compilation once** (`runtime.Function`)

## 1. Package lifecycle

`runtime.State` declares five stages: `Parsed`, `Indexed`,
`Initializing`, `Ready`, `Failed`. `Parsed` is the zero value, so a
`Package` is born at `Parsed` when `Engine.newPackage` publishes the
shell. `runtime.Package` owns every mutation through one private transition
method backed by the verified table; loaders call narrow operations such
as `CompleteIndexing`, `FailLoad`, and `MarkHostReady`. The lifecycle is:

```
                  (parse/index error)
                         ↓
Parsed → Indexed → Initializing → Ready
  │                    ↑     ↘
  │                    │      Failed (init-time; absorbing)
  │                    │
  │                    └────── Failed (load-time; initOnce unconsumed)
  └─→ Ready (host-bound package)
```

Explicit transitions and their triggers:

| From | To | Trigger | Site |
|---|---|---|---|
| — | Parsed | `Engine.newPackage` publishes the shell | `minigo.go` |
| Parsed | Failed | file parse error | `minigo.go` `loadPathFrom` |
| Parsed | Failed | index error (redeclaration, lang gate, cgo) | `minigo.go` `indexFiles` |
| Parsed | Indexed | index built; import scopes wired; `Bootstrap`/`ConstBootstrap` hooks attached | `minigo.go` `indexFiles` |
| Parsed | Ready | host-bound package publication | `runtime/package_lifecycle.go` `MarkHostReady` |
| Indexed | Initializing | first `EnsureReadyRun` that wins `initOnce` | `runtime/package_lifecycle.go` |
| Initializing | Ready | `Bootstrap` returns nil | `runtime/package_lifecycle.go` |
| Initializing | Failed | `Bootstrap` returns error or panics | `execution.Init` fail callback through `runtime/package_lifecycle.go` |
| Ready | — | terminal for initialization | |
| Failed | Initializing | load-time failure only: `initStarted` is still false | `runtime/package_lifecycle.go` |

**Terminality is explicit.** `Failed` is absorbing for *init-time*
failures, where `initOnce` has been consumed and later `MemberV` calls
re-return the cached error. A package that failed during *loading*
(parse/index errors) never consumed `initOnce`; the transition table
therefore allows `Failed → Initializing` only while `initStarted` is
false. This keeps the two failure meanings separate without widening the
public state enum.

The table also makes the remaining enum rules enforceable:

- **Monotonicity** — except for the jump to `Failed`, the stage never
  regresses. the private transition method panics rather than storing an earlier stage.
- **Init-time `Failed` cannot restart** — once `initStarted` is true,
  `Failed → Initializing` is rejected. The `initOnce` is already
  consumed, so `Run` returns the cached error without re-executing. The
  `MemberV` fast path on `Failed` therefore never re-enters bootstrap;
  the extra `EnsureReadyRun` call exists only to surface the cached
  error.
- **The indexed gate is a shadow state** — `IndexGate` (marked /
  finished) is orthogonal to `state`. A package can be `Parsed` with
  the gate open (readers block) or `Failed` with the gate closed. The
  invariant "gate closed ⟺ indexing settled one way or the other" is
  maintained only by `defer p.FinishIndexing()` in `indexFiles` and the
  parse-error path in `loadPathFrom`.

## 2. Orthogonal sub-state: const-only initialization

`constOnce` / `ConstBootstrap` implement a **second, hidden state
machine** that never appears in `Package.state`:

```
consts-unbound --(EnsureConstsRun success)--> consts-bound
```

A package may serve constants while its vars and
`init()` functions have never run — the `Ready` stage is bypassed
entirely. The coupling rules are implicit in `MemberV`:

- access to a const member, from the host or from running code, tries the
  const-only path first and may return a value while `state` is still
  `Indexed`. A package whose constants depend on a variable
  (`len(table)`) falls back to full initialization;
- in-VM access (`run != nil`) to any var or func member **upgrades** to
  full initialization first, and so does a method called on a constant.
  Go would have run the initializer before `main`; a script that only
  reads constants never runs it;
- the upgrade is skipped when `state == Initializing`: that is an init
  cycle in progress on this very goroutine, and re-entering `initOnce`
  would deadlock. The in-progress (partial) cell is served instead.

## 3. Import materialization

Each `ImportRef` is a once-cell: unmaterialized → materialized, with
exactly one load attempt. `Peek` is the non-triggering read. The blank
imports of a package are materialized and fully initialized at the head
of `Bootstrap` — before the package's own initializer runs.

## 4. Function lazy compilation

`runtime.Function` is born uncompiled (`Chunk == nil`, `Compile` hook
injected at materialization). `EnsureCompiled` compiles exactly once;
the error is cached and re-returned. This is independent of the package
lifecycle — a function materializes under `LazyInit` without the package
ever initializing, and compiles only when first called. Compilation of a
function body may itself trigger member access on other packages
(strict-lazy mode defers unresolved facts to run time instead), which is
where the compile-time/init-time interleaving comes from.

## 5. Init cycles

`Bootstrap` executes on the triggering goroutine's VM. When package A's
initializer reads a member of B, B initializes on the same goroutine
before A continues. A cycle A → B → A terminates because the second
access to A observes `state == Initializing` and serves the partial
globals — the access is **not** blocked on `initOnce`. The correctness
invariant is:

> no goroutine ever blocks waiting for an init it itself is performing.

Note that gc never faces this situation: it **rejects import cycles at
compile time** (`import cycle not allowed`), so "Go's cyclic-init
partial-read semantics" is not a gc behavior — it is the semantics
minigo's lazy loader exhibits because it tolerates cyclic imports at
all. The invariant above is therefore a requirement on minigo, not a
compatibility property.

**Not-yet-bound members fail loudly instead of re-entering the once.**
The partial-serve fast path only applies when the member cell already
exists in `Globals`. A cyclic read of a var whose cell is not yet bound —
`var Y = b.ReadY()` with `ReadY` reading back `a.Y` — cannot serve even
a partial value. `MemberV` detects that the package's `initOnce` is
already running on the calling goroutine and returns
`initialization cycle: a.Y is not bound yet`; the active initializer
fails and the error propagates through the cascade as an ordinary
dependency failure.

**Other goroutines wait.** A goroutine that is not part of A's initializer
blocks until A is `Ready`, whether it reads a member, calls a method, or
writes a variable of A. "Part of" is an explicit `runtime.InitScope`, not a
goroutine id: a goroutine started by the initializer inherits the scope, as
does a callback the initializer handed to the host, so an initializer may
join a goroutine that uses its own package. Two cases do not wait although
they are outside the scope, because the wait might never end:

- A imports the package whose initializer is asking. Go would have run that
  initializer before A's, so it can only have reached A through a value A
  registered while still initializing, and must take A as it is.
- The wait would close a cycle of waiting initializers. This remains for
  import cycles and for imports that are not loaded yet.

A's initializer can also hand work to a goroutine that was running before it,
such as a worker started by an imported package, and wait for the result.
That goroutine has to take part in the initializer:

- It joins the scope at once when it calls a function value of A, or when
  code of A calls a method of A. While A initializes, only A's initializer
  can have given it that code.
- A method of A called from other code, `job.Run()` in the worker's package,
  could as well be a second goroutine touching A for the first time. It
  waits, but the wait counts as parked. Once every goroutine of the process
  is parked with nothing left to wake it, the deadlock detector lets such
  waits end instead of failing the process. That takes 200 ms.

Reading a member through an import never ends that way: Go runs a package
only after its imports, so the value cannot have been handed over. If nothing
can go on, that is a deadlock and is reported as one.

[spec/initwait.qnt](../spec/initwait.qnt) models these rules with two
goroutines and one that an initializer starts and joins, and shows why the
simpler ones fail.

One difference from Go remains: initializers run while other goroutines are
already running. An initializer that needs a lock held by a goroutine which
waits for that initializer deadlocks. A worker that calls a method of A from
other code also keeps waiting while something else in the process is still
active, such as a ticker or a server.

## Invariants extracted for verification

- **INV1 monotonicity**: along the order Indexed < Initializing < Ready,
  the stage never decreases; `Failed` only reached from Initializing or
  the load phase.
- **INV2 terminality**: `Ready` and init-time `Failed` are absorbing;
  load-time `Failed` may initialize because `initOnce` is unconsumed.
- **INV3 at-most-once init**: `Bootstrap` executes at most once per
  package, however many accessors race.
- **INV4 serve-safety**: an in-VM member access returns a value only
  when the package is `Ready` or `Initializing`.
- **INV5 deadlock freedom**: in a cyclic import graph, every initiated
  bootstrap eventually completes (`Ready` or `Failed`). NOTE: this is a
  liveness property and is *not* machine-verified — `quint run`/`verify`
  check state invariants (safety) only. What the simulation does pin is
  the reachability direction: traces exist in which cyclic inits
  complete (and the `noPartialServeYet` witness shows the partial-serve
  path is exercised). A cycle of repeated partial serves that never
  completes is not excluded by the checked invariants. The former
  sync.Once self-deadlock is excluded structurally for the single
  goroutine the model covers: an unbound cyclic read fails the active
  initializer immediately instead of re-entering its once.
- **INV6 host const fast path**: a const may be served host-side before
  full init, but in-VM service of the same member implies `Ready` or
  `Initializing` afterwards.

## What this suggests for the production code

The enum transitions now converge in one private
`runtime.Package.advanceState`, whose legality table transcribes the Quint
model. Loader code uses narrow transition operations and cannot install
an arbitrary state; the conditional `Failed → Initializing` edge is
checked against `initStarted`. Two state
machines still live outside the enum: const-only initialization
(`constOnce`/`ConstBootstrap`) and the indexed gate. Making const-bound
explicit remains follow-up work.
