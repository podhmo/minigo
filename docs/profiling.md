# Profiling

minigo has two kinds of profiles:

| flag | env default | what it profiles |
|---|---|---|
| `--scriptprofile f` | `$MINIGO_SCRIPTPROFILE` | the interpreted program: script functions and lines |
| `--cpuprofile f` | `$MINIGO_CPUPROFILE` | the interpreter itself (Go CPU profile of minigo) |
| `--memprofile f` | `$MINIGO_MEMPROFILE` | the interpreter itself (Go allocation profile, written at exit) |

All three write pprof profiles, so you read them with `go tool pprof`. They are
written even when the script traps or calls `os.Exit(N)`, or when the tests
fail. `minigo test` accepts the same flags and reruns tests instead of reusing
a cached pass while profiling.

Use the env defaults to profile a wrapper script that runs `minigo` without
editing its command line:

```shell
MINIGO_SCRIPTPROFILE=/tmp/script.pprof ./task.sh minigo
```

## Script profile

```shell
minigo run --scriptprofile script.pprof ./tool -- args...
minigo test ./pkg --scriptprofile script.pprof
go tool pprof -top script.pprof          # by function
go tool pprof -top -lines script.pprof   # by line
go tool pprof -http=: script.pprof       # flame graph
```

Functions are named the way Go's pprof names them: `main.fib`,
`example.com/p.(*T).M`, `main.run.func1`.

Embedders use the same profiler through the API:

```go
p := minigo.NewScriptProfiler(0) // 0 = sample every 10ms
e := minigo.NewEngine(dir, minigo.WithScriptProfiler(p))
_, err := e.Run(ctx, ref, "main")
p.Stop()
_, err = p.WriteTo(f)
```

### What the samples mean

- **The samples measure wall time, not CPU time.** A clock goroutine moves a
  tick to the elapsed time every period, so a clock that runs late on a loaded
  machine loses no time. Each script goroutine checks the tick at its safepoints
  and records its script call stack, weighted by the number of ticks since its
  last check.
- **The safepoints** are before a frame is pushed, before it is popped, at loop
  back-edges, and after a call returns. Because every push and pop is a
  safepoint, the code that runs between two checks always has the same
  innermost frame. The attribution is therefore exact up to the tick period.
- **Call overhead is charged to the calling line.** The caller's share of a call
  (evaluating arguments and setting up the frame) shows on the line of the call.
  The callee is charged from its entry up to its return.
- **A host call is charged to the line that made it.** A host call (for example
  `strings.Builder.WriteString` or `time.Sleep`) has no script frame of its own.
- **Blocked time is excluded.** Time a goroutine spends blocked on a channel
  operation, a `select`, or a blocking host-call join is not counted. A ready
  channel op (a receive on a closed channel, a `select` with a ready case) does
  not block, so it is counted as run time. A host-call join, such as locking a
  mutex, counts as blocked when it spans more than one tick. Host sleeps are
  counted, because they are host calls.
- **Deferred calls are charged to the function that defers them.** That
  includes a deferred host call such as `defer time.Sleep(d)`, which has no
  script frame of its own.
- **When off, the profiler costs almost nothing.** With no profiler set, each
  safepoint costs one nil check, which is not measurable.
- **When on, it adds measurable but bounded overhead.** On the pinned
  goldmark `TestManyCDATAPerformance` workload used for interpreter
  performance work, a representative run was 34.57s without `--scriptprofile`
  and 37.25s with it (about 8%). The allocation profile total stayed at the
  unprofiled workload's size (about 5.0GB); the profiler's repeated stack keys
  reuse scratch storage rather than allocating a key per safepoint.

### Interpreter profiles

`--cpuprofile` and `--memprofile` show the interpreter's Go frames (`VM.loop`,
`VM.call`, GC). They answer "what part of minigo is slow". The script profile
answers "what part of the script is slow". To work on interpreter performance
(see `TODO.md`), start with the script profile to find the hot script code, then
use the CPU and allocation profiles on the same run to see what the interpreter
spends on it.

Two more sample types ride in the same profile:

- `-sample_index=calls` ranks functions by exact call count — a time
  profile cannot say that `f` ran 21M times.
- `-sample_index=allocs` attributes counted interpreter allocations
  (frame cells and locals, arg buffers, tuple packs, closures) to the
  script stack at the safepoint after they were made. Host-side and
  runtime-internal allocations are not tracked.

Plain `pprof -top` stays time-first: `time` is the last sample type,
which is pprof's default sort.

