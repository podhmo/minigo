# spec — formal models of minigo's implicit state machines

Quint specifications transcribing the implicit state machines of the
interpreter: lazy package initialization ([lazypkg.qnt](./lazypkg.qnt))
and who waits for it on other goroutines ([initwait.qnt](./initwait.qnt)).
See
[../docs/lazy-lifecycle-model.md](../docs/lazy-lifecycle-model.md) for
the analysis these models transcribe, and
[../docs/sketch/ja/quint-memo.md](../docs/sketch/ja/quint-memo.md) for
tooling pitfalls (Japanese).

## Running

```sh
npm install -g @informalsystems/quint

# typecheck
quint typecheck spec/lazypkg.qnt

# randomized simulation (the rust backend needs a GitHub download that
# rate-limits easily; the typescript backend just works)
quint run spec/lazypkg.qnt --backend=typescript \
  --max-steps=60 --max-samples=300 --invariant=allInvariants

# witness: cyclic init's partial-serve behavior is reachable — these
# MUST report violations; each violating trace is the witness
quint run spec/lazypkg.qnt --backend=typescript \
  --max-steps=40 --max-samples=500 --invariant=noPartialServeYet
quint run spec/lazypkg.qnt --backend=typescript \
  --max-steps=40 --max-samples=500 --invariant=noUnboundCycleYet
quint run spec/lazypkg.qnt --backend=typescript \
  --max-steps=40 --max-samples=500 --invariant=noHostReadyYet

# symbolic verification via Apalache (needs Java 21+); depth 8 covers
# indexing both cycle members plus a nested cyclic init through both completions
quint verify spec/lazypkg.qnt --init=verificationInit --step=verificationStep --invariant=allInvariants --max-steps=8
```

`initwait.qnt` instantiates one model per rule, so it takes `--main`:

```sh
# the implemented rule
quint run spec/initwait.qnt --backend=typescript --main=handed \
  --max-steps=25 --max-samples=5000 --invariant=allInvariants

# the simpler rules: these MUST report violations
quint run spec/initwait.qnt --backend=typescript --main=owner \
  --max-steps=25 --invariant=noWaitCycle
quint run spec/initwait.qnt --backend=typescript --main=scope \
  --max-steps=25 --invariant=noWaitCycle
quint run spec/initwait.qnt --backend=typescript --main=cycle \
  --max-steps=25 --invariant=importerWaits
quint run spec/initwait.qnt --backend=typescript --main=order \
  --max-steps=25 --invariant=noDeadlock
```
