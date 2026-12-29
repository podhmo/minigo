# TODO

> **Note on updating this file:** upkeep rules live in
> [`.claude/skills/todo-md/SKILL.md`](.claude/skills/todo-md/SKILL.md) —
> follow them whenever you add or complete a task. Short version: this file
> lists actionable work only (`[ ]` / `[-]`); mark finished work `[x]` — a
> periodic GC sweep appends such entries to `TODO-archive.md`.

This file tracks actionable tasks only; completed work is swept to
`TODO-archive.md` by periodic GC.
It was seeded from `podhmo/go-scan`'s TODO.md (the `minigo2` section) at
migration; history above that point lives in the source repository.

## To Be Implemented

### Correctness: language and types

- [ ] **generic inference takes the dynamic type of a host function's result** (left over from inferring from the static interface type): with `func Name[T any](v T) string { return fmt.Sprintf("%T", new(T)) }`, `Name(context.Background())` prints `*context.backgroundCtx` where go prints `*context.Context`; `io.LimitReader` and `context.WithValue` do the same (kong `TestBindFor`). A variable that holds the result is fine. The argument hint should come from the function's reflected signature.

- [ ] **a constant shift by `^uint(0)>>63` is treated as non-constant** (found by generating bindings for target-dependent constants): with `const W = 1<<100 + 32<<(^uint(0)>>63)`, `W>>70` prints 0 where go prints 1073741824, because the shift result is kept modulo 2^64.

- [ ] **minigo built for a 32-bit target prints a wide `int64` as 0** (found by running generated bindings with `GOARCH=386`): `x := int64(1<<40); fmt.Println(x)` prints 0, although `x>>30` is 1024. CI does not run a 32-bit target.

- [ ] **`reflect.Type` embedded in an anonymous interface still prints by name** (left over from printing embedded interfaces as their flattened method set): `fmt.Printf("%T", []interface{ reflect.Type }{})` prints `[]interface { reflect.Type }` where go lists the signatures. Its binding in `internal/minireflect/minireflect.go` declares method names only; `stdlib.InterfaceType` would add the signatures.

- [ ] **derive anonymous composite result types of host functions without evaluating operands** ([#1592 discussion](https://github.com/podhmo/minigo/pull/1592#issuecomment-7998208524)): `unsafe.Sizeof(strings.Split("a", "b"))` and `unsafe.Sizeof(time.After(0))` still depend on the opaque-host-result fallback, so strict lazy can size the boxed value instead of the declared anonymous result type. Represent anonymous reflect results such as `[]string` and `<-chan time.Time` accurately enough for compile-time facts, and pin non-evaluation with host functions that panic when called.

- [ ] **strict lazy compile compares an imported interface alias by value** (found in the review of [PR #1644](https://github.com/podhmo/minigo/pull/1644)): with `type Value = any` in a package that is not loaded yet, `value(1.0) == n` for an int `n` of 1 is true; go and the default mode answer false. The equality op is chosen at compile time, before the type is known.

- [ ] **strict lazy compile initializes a package to size a call or variable of it** (found pinning `lazypin_forms_test.go`, `TestLazySizeofCall`): `unsafe.Sizeof(dep.F())` and `unsafe.Sizeof(dep.V)` run the initializer of `dep` when nothing has loaded it yet, because `callResultTypOf`, `MemberTypOf` and `resolveTypeRef` ask `runtime.Member` for a func or var. If the initializer fails, the size is a guess (16). Even when it succeeds, a generic call (`dep.Id(1)`) and a call of a func variable give 16, where go and the default mode give the size of the result. Reading the declaration from the index avoids the initializer, but then array lengths such as `[C+2]int` have to be folded without it: the default mode already traps with `Len of non-array type` on `unsafe.Sizeof(dep.V)` for `type A [C<<2]int8; var V A`.

- [ ] **aliases that name each other exhaust memory** (found in the review of [PR #1644](https://github.com/podhmo/minigo/pull/1644)): for the invalid `type A = B; type B = A`, calling a function that returns `A` recurses in `Resolver.aliasOf` (`internal/typedef`) without a cycle check. It should trap.

- [ ] **`==`/`switch`: type interface method results** ([#724](https://github.com/podhmo/minigo/issues/724)): interface method results stay opaque, so comparisons such as `f.Tag == s` via `reflect.TypeOf` evaluate where gc rejects the static operand types. Add result typing through interface method sets while preserving untyped-constant and legal-interface comparison behavior.

### Host boundary

- [ ] **`unsafe.StringData` keeps every string it is given** ([docs/sketch/ja/plan-interpreter-concurrency.md](./docs/sketch/ja/plan-interpreter-concurrency.md) §3.2): the engine-wide `strDataBacks` table never drops an entry. Dropping one must keep `&view[0] == unsafe.StringData(s)` for a view that is still in use.

- [ ] **a mutex held by another Call is reported as a deadlock** ([docs/sketch/ja/plan-interpreter-concurrency.md](./docs/sketch/ja/plan-interpreter-concurrency.md) §3.4): the detector counts one process only. After the false report, later Calls that lock the same mutex fail too, probably because the abandoned `Lock` still acquires it.

- [ ] **SQL as a host-binding use case** (low priority, [docs/sketch/ja/roadmap-post-v0.1.0.md](./docs/sketch/ja/roadmap-post-v0.1.0.md) §4): not a goal of `minigo test`, only a check of how far host bindings go. With `database/sql` and SQLite bound to the host, `rows.Scan(&v)` fails with `unsupported Scan, storing driver.Value type int64 into type *runtime.Cell`, because the host cannot write through a script pointer passed as `any`.

- [-] **resolve named host interfaces without a twin at signature boundaries** (left over from [#1585](https://github.com/podhmo/minigo/issues/1585)): interface signature matching compares exact type identity only when the host interface's twin resolves in the engine, or when both sides can be spelled as package path and name. Bound, proxied and unspellable typedefs still fall back to a method-set cover, so two distinct named interfaces with the same methods can conflate there.

- [ ] **`%T` names minigo's wrapper for a failing `MarshalText`** (found while testing the position reported for an unencodable map key): `fmt.Printf("%T", err)` prints `*stdjson.jsonMarshalTextErr`; go prints `*json.MarshalerError`. `errors.As` and the message match go. The wrapper exists because `MarshalerError.sourceFunc` is unexported (`jsonMarshalerErr`, `internal/stdlib/json/json.go`).

- [ ] **a slice the host keeps from a view does not alias the script slice** (left over from sharing named host slices of slices and maps with script slices): a view hands each host call a copy, so a slice the host retains, or an inner slice a host method returns (`func (r *Rows) Next() []string`), is detached from the script slice. The other way round, a slice or map element that script code stores into a `[][]string` unboxed from a host-made `Rows` does not reach the host; bytes do.

- [ ] **a host `[]string` result loses its spare capacity** (found in the review of [PR #1645](https://github.com/podhmo/minigo/pull/1645)): when a host method or a `minigo.WrapFuncResults` function returns a slice with `cap > len`, the script slice has `cap == len`, so `xs[:cap]` panics and an `append` does not write into the host's array.

- [ ] **converting a host container that holds itself overflows the stack** (found in the review of [PR #1645](https://github.com/podhmo/minigo/pull/1645)): `hostbridge.GoValueOf` walks a `[]any` or `map[any]any` returned by a host method without a cycle check. `minigo.WrapFuncResults` keeps such a result boxed instead.

- [ ] **a pointer to a script slice does not convert to a pointer to a host slice type** (found while testing named host slices of slices and maps): `(*sort.IntSlice)(&xs)` and `(*net.Buffers)(&src)` trap `cannot convert *[]int to *sort.IntSlice`.

- [ ] **a literal of a map type bound with `minigo.HostTypeOf` traps** (found while testing named host slices of slices and maps): `Table{"a": 1}` for `type Table map[string]int` reports `cannot initialize host type hostsliceview.Table with fields`.

- [ ] **an elided element literal in a bound host slice type traps** (found while testing named host slices of slices and maps): `Rows{{"d"}}` for `type Rows [][]string` bound with `minigo.HostTypeOf` reports `unsupported embedded type expression <nil>`; `Rows{[]string{"d"}}` works.

- [ ] **a `:=` variable bound to a host package variable has no declared type on later assignment** (left over from the same fix for host struct fields, elements and pointees): `ip := net.IPv4zero; ip = []byte{4, 3, 2, 1}; ip.String()` traps. `Bind` receives the variable's value only, so an interface-typed variable looks the same as a concrete one.

- [-] **general source-twin → host conversion at the host boundary**: `toReflectValue` + `fillHostStruct` now convert a script struct to a fresh host struct when `runtime.HostNamedIs` matches — concrete `T`/`*T` parameters and host field writes (net/http's `r.pat` in #1082). Still open: `any`/`error`-typed boundaries keep `*struct{...}` projections, so type-switching host helpers (the `os.Is*` case, today covered only by `hostErrTwins` for `*fs.PathError`) still see adapters; the conversion is also a snapshot, not an alias.

- [-] **a nil of a named host func or chan type reads as untyped nil**: a host function that returns a nil `http.HandlerFunc` gives `NIL`, so storing it in an interface makes it `== nil` (go: false). Nil pointers, and nils of unnamed types such as `func(*http.Request) (*url.URL, error)`, keep their type.

- [-] **`Engine.Call`: named host maps/structs stay boxed as args** (leftover of the container-args fix, #668): `SnapshotOf` unboxes an unnamed `map[K]V` arg into `*runtime.Map` — index/`len`/`range`/index-assign all work, nested maps too (`TestCallArgs`) — while a named map or struct keeps its `*runtime.GoValue` box so member/method dispatch survives, the same rule `goValueOf` applies to named slices. `m[k]` on a named map therefore still traps `index on *runtime.GoValue` at the use site; the arg boundary also now diverges from the result boundary by design (host call results still box maps — an arg has a declared param shape to satisfy, a result does not).

- [-] **scriptData fills fields before its eager methods run** (found while fixing the host-marshal boundary): a struct's `any` projection marshals exported fields first, then invokes template-callable methods — `{{.Hello}} {{.N}}` where `Hello` increments `N` prints `hi 1` where gc's lazy evaluation prints `hi 2`. Reordering inside the projection just moves the divergence (gc's `{{.N}} {{.Hello}}` prints `1 hi`); fidelity needs lazy entries, which a plain map cannot express. Confirmed bound-path only — under `--src text/template` the interpreted evalField walks the script Struct lazily and prints `hi 2` like gc. No lazy shape exists for a host call: `reflect.StructOf` cannot synthesize methods and a `map[string]any` materializes values eagerly, so `hi 1` is the honest bound-path answer until the projection can present a lazy view (e.g. a custom reflect.Value facade). A lazy Entries experiment on marshal.go was tried and reverted — func fields are never invoked by a template walk anyway, and lazy values broke callers that read Entries directly.

- [-] **a template function's parameter of a function-local type fails**: with `type local struct{}` in `main`, `func(l []local)` in a `FuncMap` fails with `expected []main.local; got []main.local`, because `runtime.FuncSigOf` carries no local types.

### Source-interpreted packages (`--src`)

- [-] **`--src html/template` traps in `Execute`**: `Parse` completes, but `set field Cmds: parse.CommandNode.Args: cannot use *runtime.Struct as parse.Node` follows, because the bound `text/template` holds host parse types while the script's `parse` package is interpreted. The types have to be the same on both sides: bind `text/template/parse`, or force `text/template` into source mode with `--src html/template`.

- [-] **oapi-codegen needs `--src` for two packages** (realworld candidate, [docs/sketch/ja/experiment-oapi-codegen.md](./docs/sketch/ja/experiment-oapi-codegen.md)): it runs with `--src text/template,encoding/json`. `encoding/json` may no longer be needed since the named-tag bug (difffuzz `json_unmarshaljson_namedslice`) is fixed; verify it in usecasefuzz `realworld/tasks/oapi-codegen-examples`. `text/template` stays, because binding the real engine is out of scope. Speed experiments are in [docs/sketch/experiment-oapi-codegen-perf.md](./docs/sketch/experiment-oapi-codegen-perf.md).

- [-] **`--src sort` traps on `reflect.Swapper`** (residual of the unsafe.Pointer item): `sort.Slice` reaches the unsupported member of the reflect facade. `--src strings` works.

- [-] **source-interpreted `net/netip` fails at package init** (found adding P2-13 parity cases): `ModeSource` loading of `net/netip` makes any member call trap `cannot use interface value as EmptyInterface` — its `unique.Make`-based interning goes through `unsafe.Pointer`, which the source interpreter cannot model. Bound `netip` works (`TestGeneratedBindExtras`), so parity coverage for netip stays bound-only until the source side can init. Tracked in docs/ja/open-questions.md (src-netip — v0.1 keeps bound-only; post-v0.1 starts as investigation before choosing limited intrinsics, policy, or a general unsafe model).

- [ ] **`os/user.Current()` traps** ([docs/sketch/ja/experiment-selfish.md](./docs/sketch/ja/experiment-selfish.md)): it stops at `undefined: _C__SC_GETPW_R_SIZE_MAX`, a constant of the package's cgo files, before callers can use portable fallback paths. Bind `os/user` directly, select its non-cgo files, or document `os.UserHomeDir` as the workaround.

- [ ] **real HTTPS through source-interpreted `net/http`** ([docs/sketch/ja/experiment-selfish.md](./docs/sketch/ja/experiment-selfish.md)): selfish reached `cannot convert *http.Header to *http2.Header` during HTTP/2 setup before a real gist upload; check whether it still does. `httptest.NewTLSServer` and its client talk to each other in about a second, and P-256 works. The hooks of `httptrace` that the host's dialer calls (`ConnectStart`, `ConnectDone`, DNS) never run, because the interpreted `internal/nettrace` key is not the host's (gorilla/websocket `TestTracingDialWithContext`).

### Public API and module model

- [ ] **replace `InternalReplHooks` with a narrow REPL backend contract** ([docs/sketch/ja/plan-public-package-boundary.md](./docs/sketch/ja/plan-public-package-boundary.md)): embedded REPL sessions are public through `repl.New`, but the frontend still reaches a large internal hooks object covering VM construction, compile hooks, type dispatch, package loading, and formatting. Design a grouped capability/backend interface small enough to become the supported embedding seam, then remove the internal-type handoff.

- [ ] **`Engine.Call`: opt-in write-through for container args** (Devin Review on #672): snapshot args are copies — script writes to an unboxed map/slice never reach the host value, and a Go map arg looks like a reference, so the trap is silent. *If* a real write-back use case shows up (out-param accumulation, a registry shared across Calls), add a `Ref`-style opt-in wrapper that keeps the host map live, backed by a borrow/commit pass like `borrowBytes`/`copyBackBytes`.

- [ ] **collect typed-call conversion use cases before deciding `CallAs[T]`** (docs/ja/open-questions.md typed-call-api): gather embedding examples that are awkward with `RunResult.As`, then choose among no new API, a shallow scalar/simple-conversion helper, or a shared deep conversion contract.

- [ ] **multi-module sessions and target-module switching**: v0.1.0 rejects directory refs owned by a nested module because one engine has one fixed module graph. A future design may retarget a user-supplied ref to its owning module, covering workspace membership, package caches, type identity, allowed roots, local replaces, and whether directory/file/import-path refs share one rule.

### Performance

- [ ] **starting a `range` over a map costs time proportional to its size** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §4, `$GOROOT/test/maplinear.go`): taking elements out of a work set one by one, `for len(m) > 0 { for k := range m { delete(m, k); break } }`, is quadratic. 10,000 elements take 5.0 seconds, and 1.2 milliseconds in go. Take the keys lazily instead of all at the start.

- [x] **`sort.SearchInts`, `SearchStrings` and `SearchFloat64s` copy the whole slice on every call** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §5): 10 ms for 100,000 elements, and 94 ns in go. `slices.BinarySearch` reads the script slice in place; do the same.

- [x] **bind `crypto/md5`, `crypto/sha1` and `crypto/sha512`** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §5): hashing 1 MB takes 2 to 8 seconds interpreted. `crypto/sha256` is bound and takes 1.4 ms.

- [ ] **bind `go/format`** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §5): `format.Source` of a 10 KB file takes 1.7 seconds interpreted, and `examples/minigo-generate` already binds it by hand. Decide what `format.Node` does with nodes of the interpreted `go/ast`.

- [-] **range-over-func pays a Go call per element; no compiler lowering**: `for k := range maps.Keys(m)` now drives the loop body straight from the native producer (`BuiltinFunc.DirectYield`), and a seq whose elements exist up front (`SeqSource.Materialized` — `slices.Values`, `strings.SplitSeq`, `SeqOf`-built producers) ranges through a plain slice iterator (`'q'` kind), no per-element call. A script-written `iter.Seq` still goes through `VMCaller.Call` per element (~2x): lowering it needs a cheaper VM call path for script yields, or coroutine lowering in the compiler.

- [ ] **Data-structure / algorithm-level performance candidates** (from a code review of the VM; land each separately with before/after numbers). They keep heavy scripts far from the ~3 min pain threshold; a task that scans every file (grafana-openapi) can never beat go on run speed alone. The figures of the review predate [#1709](https://github.com/podhmo/minigo/issues/1709), so profile again first.
  - [ ] **`runtime.Tag` allocates a fresh `*Named` per tagging**: every call site passes a fresh payload (measured in #1298), from re-tagging binop results, constants and host scalars. Options: a bounded per-engine (typedef, scalar payload) → `Named` table, or leave a binop result untagged for the assignment to stamp, which needs an audit of the type rules.
  - [ ] **selector resolution re-searches by name**: `FieldRef.find` still walks embeddings when the declaration gives no path, and dynamic interface dispatch is not cached.
  - [ ] **a boxed local allocates a `*Cell` per bind** (`OpNewLocal`): needed when an earlier bind was captured; removing it for the others needs capture analysis per slot.
  - [ ] **`TypeOf(ElemZero(td))` builds a whole zero value to learn an element type**: `append` does it only when an argument may need converting; the JSON and `utf8` paths still do. Add e.g. `VMCaller.ElemTypeOf(td)`. The type is more precise than today's (`typeOfValue` maps every integer kind to `int`), so compare with go over named types, aliases, generics and function-local types.
  - [ ] **later / larger**: a shared contiguous value stack for frames, memoized element typedefs and zero values, a tagged `Value` instead of `any`.

- [-] **a host `Read(buf)` copies the whole buffer back** (measured during the #951–#953 review): `internal/hostbridge/callhost.go` rewrites all of a `[]byte` argument rather than the n bytes read. A 100-byte `Read` into a 32 MB buffer takes about 50 ms.

- [-] **per-call cost of host methods and interpreted stream packages** (measured in the #955 review, again on f70e964): `bufio.Reader.ReadByte` costs about 1.5µs, `text/tabwriter` about 40µs per `Fprintf`, `bufio.Scanner` about 1µs per line. What is left of a host call is the marshalling in `CallReflectFunc` and `reflect.Value.Call`.

- [-] **`--src` template execution hot-path profiling** (perf): after host members moved to the select-site cache, what is left is `structDataHost`/`reflect.StructOf` and the `minireflect` round trips in `evalPipeline`. Profile again before the next fast path.

- [ ] **perf: cache builtin typedefs on the VM** ([docs/sketch/ja/improvement-ideas.md](./docs/sketch/ja/improvement-ideas.md) P2): cache builtin typedefs on the VM so that `VM.builtinTypedef` calls stop taking the environment lock.

- [-] **perf: slow public-library tests, second season** ([#1747](https://github.com/podhmo/minigo/issues/1747)): of the 43 tests, 20 pass within 60 seconds, 15 pass more slowly, and two goldmark tests of deeply nested lists do not end in 300 seconds ([measurements on f70e964](https://github.com/podhmo/minigo/issues/1747#issuecomment-8177573444)). No candidate below brings those two under 60 seconds.
  - [ ] remember that a struct, a pointer to one or a slice fits a declared type (`coerceStore`): on shortened copies, 2% to 6% off the goldmark tests and 4% off sjson.
  - [ ] a loop that fills a byte slice (`for i := range b { b[i] = 0 }`) runs one element at a time; x/mod zip `TestCreateSizeLimits` clears 500MB this way and takes 264 seconds. gc compiles this shape to a memory clear.
  - [ ] libtests still skips tests that now pass within seconds: try to remove three of testify, goldmark's `TestManyDecl…`, `TestManyComment…` and `TestManyProcessingInstruction…`, and regexp2 `TestMono_Basics` from `skip.tsv`.

- [ ] **a panic in a script `Write` or `Read` is lost after a host `Reset`** (found in #1747): `w := bufio.NewWriter(io.Discard); w.Reset(p); w.Flush()` returns the panic of `p.Write` as an error, where Go panics; `(*flate.Writer).Reset` and `(*bufio.Reader).Reset` do the same. The proxy that the constructors use panics; the one for the arguments of host methods (`scriptIface`) returns the error, because a host goroutine may be the caller. The arguments of host methods also lose the type of a typed nil: a nil `*T` whose `Write` accepts a nil receiver works in `flate.NewWriter(w, 1)` but not in `Reset(w)`.

- [ ] **generated error types of bound packages have no methods** (found in #1747): `base64.CorruptInputError(3).Error()` traps, and `err.(base64.CorruptInputError)` is false for an error that `DecodeString` returned. `internal/cmd/genbind` writes a named basic without `HostScalar`; `compress/flate` sets it by hand.

- [ ] **perf: prototype integer instructions that skip the type checks** ([docs/sketch/ja/investigation-vm-instruction-cost.md](./docs/sketch/ja/investigation-vm-instruction-cost.md)): a loop of `int` arithmetic takes about four times as long as in a minimal interpreter with the same boxed values, so most of an instruction is checking what it was given. Compare emitting typed instructions where the declaration decides with specializing an instruction after its first run. The result decides whether unboxed scalars are worth a change of `runtime.Value`.

- [ ] **decide whether `cmd/minigo` collects garbage less often** ([docs/sketch/ja/investigation-vm-instruction-cost.md](./docs/sketch/ja/investigation-vm-instruction-cost.md) B): `GOGC=400` takes 11% off the same tests for 10 to 30 MB more memory. `docs/sketch/experiment-frame-path-perf.md` had decided against it for 6%. A `GOGC` set by the user has to win, and a library must not change it.

- [ ] **perf: use chunk `MaxStack` to pre-reserve contiguous operand-stack windows** ([docs/sketch/ja/improvement-ideas-review.md](./docs/sketch/ja/improvement-ideas-review.md) P3): frames already use `(base, sp)` windows into the goroutine-shared `v.vals` arena, and `bytecode.Verify` computes `MaxStack` only to discard it. Re-measure `frame.push`/`pop` and test storing `MaxStack` on `bytecode.Chunk` to reserve each frame window; do not reintroduce per-frame stacks.

- [ ] **perf: what is left of `encoding/json/v2`** (measured on 2000 round trips of `struct{ A int; B []string }`: about 2.5s, against 0.07s for the bound `encoding/json`): about half is `jsontext`, 40% is `v2`. Small steps: `jsonwire.AppendQuote` still costs about 1.5µs per input byte, and a member promoted from an embedded host value (`addressableValue.Field` over `reflect.Value`) is resolved again on every call. More than that needs a host tokenizer behind `jsontext`, whose state `v2` reaches into.

- [ ] **investigate a CI performance gate or report** (docs/ja/open-questions.md perf-gate): no v0.1 release contract. First measure a representative benchmark suite and CI noise, then choose among a hard startup-time gate, informational benchstat PR reporting, or the current per-PR measurement practice.

- [ ] **review further normalization**: the first three proposals of the [survey](./docs/sketch/ja/exploration-normalization-opportunities.md) landed (#1718, #1720, #1721, #1722). Decide from its §3 measurements whether any of the rest (host embedding lookup, signature comparison, global name resolution) warrants a task.

### Validation and coverage

- [ ] **differences left by the public library tests** ([libtests](https://github.com/podhmo/minigo-usecasefuzz/tree/main/libtests); every differing test is on the [`libtests-data`](https://github.com/podhmo/minigo/tree/libtests-data) branch). Remove each line below when its test agrees.
  - [ ] `fmt.Sscanf` ignores `fmt.Scanner`: a `*big.Rat` with `%f` or a `*big.Int` with `%d` fails (go-humanize `TestBigByteParsing`, `TestParseVeryBig`).
  - [ ] `reflect.ValueOf(f) == reflect.ValueOf(f)` is false for one function `f` (semver `TestParseConstraint`).
  - [ ] `debug.Stack` names the frame of a panic `runtime.gopanic` where go prints `panic` (chi `TestRecoverer`).
  - [ ] go-cmp's `internal/function` `TestNameOf`: 4 names differ; not isolated yet.

- [ ] **what Go's own tests found** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §4), one line for each cause; each is pinned as `PENDING` in `testdata/difffuzz` under the name in parentheses. The first four return a wrong value without a trap.
  - [x] `min` and `max` compare unsigned integers as signed: `min(uint(1<<63), 3)` is `1<<63` (`lang_min_max_uint`).
  - [x] a float constant times a typed integer constant becomes a `float64`: `d := 1e3 * time.Millisecond` is not a `time.Duration` (`const_float_times_duration`).
  - [x] a host `color.RGBA` in an interface arrives as `*color.RGBA`, so `c.(color.RGBA)` fails (`image_color_value_as_pointer`).
  - [x] a panic in `MarshalJSON` of a value logged through `slog.NewJSONHandler` is lost: `{}` instead of `!PANIC: ...` (`slog_json_marshaler_panic`).
  - [ ] `bits.Div64` and its relatives panic with a nil value instead of a runtime error (`bits_div_panic_value`).
  - [ ] `reflect.Type.Bits` panics for `uintptr` (`reflect_uintptr_bits`).
  - [ ] an explicit pointer type argument, `from[T, *T](...)`, does not satisfy `interface{ Set(string); *B }` (`generic_pointer_constraint_explicit`).
  - [ ] `type C comparable` used as a constraint is satisfied by no type (`generic_named_comparable`).
  - [ ] a constraint with `~struct{ Value T }` does not bind `T` in the function body (`generic_constraint_struct_param`).
  - [ ] `U.M` for `type U = G[string]` finds no method (`generic_alias_method_expr`).
  - [ ] a type may declare several methods named `_` (`lang_blank_methods`).
  - [ ] `case x := (<-c):` in a `select` traps (`lang_select_paren_recv`).

- [ ] **`minigo test -timeout` does not stop some deeply recursive tests** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §5): `encoding/asn1` `TestUnmarshalNestingLimitSlice` and `fmt` `TestScanInts` were still running 20 seconds after the limit. Cause not isolated.

- [ ] **`minigo test` binds only `SetGODEBUG` of `internal/testenv`** ([docs/sketch/ja/goroot-tests.md](./docs/sketch/ja/goroot-tests.md) §3): tests of the standard library stop before they start, 95 in `bytes` alone. `--src internal/testenv,internal/race` gets past that; make it the default for packages below GOROOT, or bind the rest.

- [-] **a template calls every method of a script value it is given** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §2): the bound `text/template` and `html/template` receive a script struct as a struct whose fields hold the results of its methods without parameters.
  - [ ] a named method is called before the template runs, even when the action that names it is not reached.
  - [ ] a niladic method that returns an error does not stop the template with that error, and a method that needs arguments is true in `{{if .Add}}` instead of an error.
  - [ ] a nil script pointer arrives as an untyped nil: `reflect.ValueOf(.)` in a template function is invalid, and errors name neither its type nor that of a script struct.
  - [ ] `{{html .M}}` for a map of script values prints an address in `html/template`.
  - [ ] a host function other than a template that takes `any` still gets the results of all such methods.

- [x] **`minigo test`: `t.Chdir`**: not supported. `os.Chdir` of a script moves the working directory of its engine, so `t.Chdir` can do the same and restore it in a cleanup.

- [ ] **what logrus and go-cmp still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §5): `reflect.StructOf` (go-cmp's `cmpopts.SortMaps`), and the frame limit (50,000), which go-cmp reaches before it detects a transformer that never ends. Three logrus tests start their own test binary, which `minigo test` does not have, and `TestCallerReportingOverhead` measures speed.

- [ ] **what ten more libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §7), one line for each cause.
  - [ ] `testing/synctest` traps: it needs a scheduler that knows when every goroutine of a bubble waits, and a fake clock (urfave/cli, 2 tests).
  - [ ] `reflect.ValueOf(json.RawMessage(b)).Convert(reflect.TypeOf([]byte{}))` is empty (validator `TestJSONValidation`).
  - [ ] `golang.org/x/crypto/sha3` traps on `cannot keep a pointer to [200]uint8 as *[25]uint64` (validator `TestEthereumAddressChecksumValidation`).
  - [ ] `errors.Unwrap` returns nil or an element when `Unwrap() error` returns an error whose own type is a `[]error`, such as `type chain []error` (go-multierror `TestErrorUnwrap/with_errors`).
  - [ ] `reflect.Value.IsZero` is false for a zero complex number read from a struct field or made by `reflect.Zero` (validator `TestPrivateFieldsStruct`).
  - [ ] `reflect.Type.Name` of `V[Sub]` is `V`; go gives `V[main.Sub]` (validator `TestValuerInterface`).
  - [ ] `net.ListenUnixgram` is not bound (zerolog `TestMultiWrite`).
- [ ] **what the next ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §8), one line for each cause.
  - [ ] calls nest at most 50,000 deep, where go stops at 1 GB of stack: three tests of expr nest deeper. More frames overflow the stack of the host when `fmt` or `sort` calls back into the script.
  - [ ] a script struct that embeds `reflect.StructField` cannot be read through `reflect` (participle `TestStructLexer`).
  - [ ] `json.Unmarshal` into a `type T time.Time` without methods parses a time instead of failing.
  - [ ] `reflect` traps on `StructOf`.
  - [ ] expr's memory budget tests and its generated test run out of memory or time, as do go-toml's data sets of several megabytes. Profile before choosing what to change.
- [ ] **measure ten libraries that were never run** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §12): v0.3.0 waits for 90% on the first run. The last twelve rounds gave 33%, 71%, 43%, 67%, 74%, 74%, 72%, 77%, 65%, 52%, 36% and 66%.
- [ ] **what the third ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §9), one line for each cause.
  - [ ] `os.NewFile` is not bound (gin `TestBadFileDescriptor`). A script must not reach a descriptor of the host that it did not open.
  - [ ] a `[]*T` or a map field that protobuf reads as `[]pointer` through `unsafe` traps.
  - [ ] a `sync.Pool` `Get` and `Put` pair takes 4 µs, and a test for one MIME type 10 µs: mimetype and go-runewidth run out of time.
- [ ] **what the fourth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §10), one line for each cause.
  - [ ] `&time.Ticker{C: ch}` with a channel of the script traps (benbjohnson/clock under zap, 4 tests).
  - [ ] `&s[0]` of a number slice viewed as another type through `unsafe.Slice` traps when the view may be written or kept. Only a view that is read is a copy.
  - [ ] adding the offset of a zero-size last field to the address of its struct (`(*struct{})(unsafe.Pointer(uintptr(unsafe.Pointer(s)) + unsafe.Offsetof(s.Z)))`) traps with `cannot convert int to *struct{}`. `reflect.NewAt` on the field works.
  - [ ] `testing.RunTests` and `testing.InternalTest` are not bound (testify's `suite` tests of itself).
  - [ ] **a background goroutine can crash the host process when its program ends** (seen once in about ten runs of regexp2 `TestBacktrack_CatastrophicTimeout`): the unwind of a stopped goroutine (`procExit`) runs its deferred calls, so one that sleeps between `mu.Unlock()` and `mu.Lock()` under a `defer mu.Unlock()` unlocks twice, a fatal error of the host. Go runs no defers there, but skipping them would leave a mutex that a package variable holds locked for the next `Engine.Call`.
  - [ ] bitset, regexp2 and testify run out of the 60 seconds of a package; see [#1747](https://github.com/podhmo/minigo/issues/1747).
- [ ] **what the fifth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §11), one line for each cause.
  - [ ] modern-go/reflect2 (json-iterator, about 50 tests) keeps a `*sliceHeader` of any slice, reads a map as an `unsafe.Pointer` and links to `reflect.mapiterinit` and `reflect.unsafe_New`. It is far from the commonly used forms of `unsafe`; decide whether to replace the package instead.
  - [ ] json-iterator encodes a struct whose one field is a nil pointer to an unsupported type as an error instead of `{"Obj":null}` (`Test_func_pointer_type/encode_null_is_valid`); not isolated yet.
  - [ ] an elided map literal inside a slice literal (`[]map[string]int{{"a": n}, f(&n)}`) reads `n` after the call, where go reads it before.
  - [ ] `b := func() []W { ... }()` followed by `b = named` leaves `b` with the named type.
  - [ ] in strict-lazy mode, `y := lib.V` for an interface variable of a package not yet indexed, then `y = "a"`, traps with `cannot use constant "a" as int`.
  - [ ] ulid, sprig and go-pretty have 14 tests that each need more than 12 seconds: random numbers, bcrypt, RSA keys and loops over all runes. json-iterator has one more.
- [ ] **what the sixth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §13), one line for each cause.
  - [ ] `reflect.Value.Bytes` of a slice whose elements have a named byte type (`[]B` with `type B byte`) returns a `[]B`, which traps where a `[]byte` is wanted (msgpack `TestTypes`, mapstructure `TestWeakDecodeNamedBytesToString/named_elements_slice`). The elements carry their type, so the two slices cannot share them as they are.
  - [ ] blackfriday converts every substring of its inputs unless `testing.Short()`; nine or so of its tests need more than 20 seconds.
- [ ] **what the seventh ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §14), one line for each cause.
  - [ ] `reflect.ValueOf(s).UnsafePointer()` of a string is not equal to `unsafe.Pointer(unsafe.StringData(s))`: `unsafe.StringData` copies the bytes into a slice of its own.
  - [ ] loops over many bytes: jsonparser scans 100 MiB and 8 MiB of input one byte at a time (4 tests of 27 seconds to more than 200), and gofrs/uuid makes ten million UUIDs in one test.
- [ ] **what the eighth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §15), one line for each cause.
  - [ ] `unix.IoctlGetWinsize` traps, as every system call of a script does except the `TCGETS` that asks whether a descriptor is a terminal (go-flags, 6 help tests). Decide whether the size of a terminal may be read the same way.
  - [ ] tests that compare a duration with a limit: gomarkdown parses adversarial input within 2 seconds, and pongo2 does so in 3 tests.
  - [ ] `json.Unmarshal` into a time, `(*time.Time).UnmarshalText` and `FileInfo.ModTime` use the zone of the host after the script assigned `time.Local`.
  - [ ] an error whose `Error` method panics prints as its fields inside `errors.Join`.
- [ ] **what the ninth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §16), one line for each cause.
  - [ ] a template cannot call a method without `String` or `Error` on a field of a type such as `type V int` (`{{.V.Label}}`): it stops with an error.
  - [ ] the address of a field in `reflect` (`UnsafeAddr`, `Pointer`) is not the address of its struct plus the offset (ozzo-validation, 1 test).
  - [ ] a signaling NaN of 32 bits becomes a quiet one: `math.Float32bits(math.Float32frombits(0xff800001))` gives `ffc00001` (cbor `TestNaNConvert`), because a float32 is kept as a float64.
  - [ ] `signal.Notify` traps. Decide whether a script may receive the signals of the process.
  - [ ] names of bound packages that are still undefined: `exec.Cmd`, `os.Process`, `os.FindProcess`, `reflect.ValueError`, `bytes.FieldsFuncSeq`, `os.CopyFS`, and the constants of `syscall`. `os` and `os/exec` need a decision on what a script may start or stop.
  - [ ] cbor's inputs of 65,535 levels and of millions of elements, etree's 100,000 random inputs and two tests of gqlparser that count steps on large queries run out of time or depth.
- [ ] **what the tenth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §17), one line for each cause.
  - [ ] go-clone copies structs as bytes (`copy((*[1 << 30]byte)(dst)[:n], (*[1 << 30]byte)(src)[:n])`) and builds interface values from their two words; both trap (go-sqlbuilder, 11 tests of `Clone`).
  - [ ] `*(*[]string)(unsafe.Pointer(&xs))` of a `[]S` with `type S string` traps with `cannot use []S as []string`: the elements carry their type.
  - [ ] `debug.Stack()` ends with the frame of the test instead of the one in `testing.go` (ojg `TestError`).
  - [ ] a method promoted from an embedded host value (`e.WriteString` with `bytes.Buffer` embedded) looks up the declared field path again at every call, because the answer is not stored while the embedded type is a host one (hjson-go `TestCircularReference` needs 3.1 seconds and allows 3).
  - [ ] gojq's `TestCliRun` runs all of its command line cases in one test, several on arrays of 50,000 elements, and needs more than 170 seconds.
  - [ ] a program that asks for the size of a terminal through `golang.org/x/sys/unix` stops: `gojq` itself cannot start (see the eighth ten).
- [ ] **what the twelfth ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §19), one line for each cause.
  - [ ] `unsafe.Slice((*Param)(unsafe.Pointer(&ints[0])), n)` returned as a named slice type traps with "cannot use []int as Params" (lipgloss). It needs the same writable view of other-typed elements as goja's typed arrays.
  - [ ] tests that insert tens of thousands of items or compile every regular expression need more than 170 seconds (tidwall/btree, go-immutable-radix `TestRadix_HugeTxn`, tidwall/pretty `TestRandom`, chroma `TestCompileAllRegexes`, apd `TestGDA`).
  - [ ] the blank first field of an `atomic.Pointer[T]` has the type `[0]*uint8` in `reflect`, where go has `[0]*T`, and `reflect.TypeOf` of a copied one names it `AtomicBox`.
- [ ] **what the eleventh ten libraries still need** ([docs/sketch/ja/roadmap-library-compat.md](./docs/sketch/ja/roadmap-library-compat.md) §18), one line for each cause.
  - [ ] `unsafe.Slice((*uint16)(p), n)` over bytes traps when the slice is written, kept or passed on (goja's typed arrays: export, `fill` and search). A pointer to one number of another type follows the memory; a slice of them does not yet.
  - [ ] the words of a `big.Int` cannot be hashed as bytes (goja `TestMapHash`).
  - [ ] a word stored through a kept `*iface` pointer is read when it is stored: a later write to the memory it points to is not seen through the interface value.
  - [ ] tests that wait for the garbage collector to clear a weak map or run a finalizer (goja, gopher-lua `TestLocalVarFree`).
  - [ ] a `*testing.T` set into a parameter through `reflect` is not the script's one (goja `TestToValueInterface`).
  - [ ] goja's parser test nests deeper than the 50,000 calls a script may (`TestParseNestingDepth`).
  - [ ] `os.ProcAttr` is not bound (gopher-lua `TestGlua`). It waits for the decision on what a script may start.
  - [ ] gopher-lua's `TestLua` runs Lua's own test suite, 2.5 seconds under go, and needs more than 170 seconds.
- [ ] **a variable keeps the named type of a later value when its own type was inferred**: with `func Map[R any](f func() R) []R` and `type N []string`, `r := Map(func() string { return "" }); r = N{}` leaves `r` a `main.N` where go has a `[]string`. The compiler does not know the type of `r`, so it cannot emit the conversion.
- [ ] **`math/big`'s own tests do not run under `minigo test`** (found with shopspring/decimal, where in-place shifts and squares of more than 700 bits were silently wrong): `internal/stdlib/asmimpl.go` repeats what `arith.go` has as `lshVU_g` and its neighbours. `math/big`'s own tests need `testenv.Builder` before they run under `minigo test`; add them to `tools/tmpltests`.

- [ ] **the address of a field is not the address of its struct plus the offset** (found while adding `unsafe.Add`): `uintptr(unsafe.Pointer(&s.f)) - uintptr(unsafe.Pointer(&s))` prints a number unrelated to `unsafe.Offsetof(s.f)`. `unsafe.Pointer(uintptr(p) + off)` does find the field. An array has the same gap: `reflect.ValueOf(&a).Pointer()`, `%p` and `uintptr(unsafe.Pointer(&a))` agree with each other but not with those of `&a[0]`; all three, and the table that turns an integer back into a pointer, have to change together. `%p` of `&a[0]` also prints the reference's own address, not the element's.
- [ ] **a type declared over another package's interface is not an interface to the VM** (found while fixing `reflect.Type.Implements`): with `type S fmt.Stringer`, `map[S]int{C(1): 1}` traps with "cannot use C as S". `identSpecIface` and `isIfaceTypeExpr` look at plain names only, so `TypeDef.IfaceBase` stays false for a selector.

- [-] **a function without a body silently does nothing**: when a third-party package implements a function in assembly and has no `purego` version, a call that returns nothing is a no-op, so the caller continues with wrong data. It should trap and name the function. A declaration that takes a function (`synctest.Run`) traps now; the others still do nothing.

- [ ] **`--src fmt` cannot print a nil pointer field**: `fmt.Sprintf("%v", struct{ P *T }{})` traps with `cannot convert nil to uintptr`, because a nil `unsafe.Pointer` does not convert.

- [-] **Use-case-fuzz leftovers** (deferred; [docs/sketch/ja/fuzz-usecase.md](./docs/sketch/ja/fuzz-usecase.md) §2-3): run the minigo-usecasefuzz corpus again after each boundary-affecting round. On f70e964 all 46 cases pass except lim-cgo (cgo is unsupported, so its driver never registers).
  - [ ] **reflect-facade leftovers** ([docs/sketch/ja/experiment-yaml-reflect.md](./docs/sketch/ja/experiment-yaml-reflect.md) §5): decide whether to flip `net/url`'s default from the escapes-only intrinsic to source interpretation. `internal/*` knob packages may want a shared stub layer if more stdlib source paths need them.

- [-] **difffuzz harness** ([docs/sketch/ja/difffuzz-harness.md](./docs/sketch/ja/difffuzz-harness.md); fix loop: `.claude/skills/difffuzz`): the harness is landed. Open work is the `PENDING` cases under `testdata/difffuzz` and new findings from generated probes.

- [-] **a member missing from a bound package traps `undefined`**: the bound table hides the source declaration, and there is no fall-through per member (`os.NewFile`, `net.ListenUnixgram`, `testing.RunTests`). Add a `Bind` entry for each one that a real program needs.

- [ ] **CI/test speedup leftovers** ([docs/sketch/ja/ci-test-speedup.md](./docs/sketch/ja/ci-test-speedup.md) §5): open questions from the CI speedup — sharing compiled stdlib packages across engines in one test binary, a lighter race job, and per-PR cache saving.

### Tools and UX

- [-] **`minigo test`: run `go-classic-mpa-sample`'s `internal/web`** ([docs/sketch/ja/roadmap-post-v0.1.0.md](./docs/sketch/ja/roadmap-post-v0.1.0.md) §4): with the driver emptied and `golang.org/x/crypto/argon2` bound to the host through `x/testkit`, every test that does not open the database matches `go test` (144 of 154). Left: plain `minigo test` still stops at the bodiless `cpu.cpuid` of `golang.org/x/sys/cpu`, and interpreting argon2 at its production cost takes minutes, so the command needs a way to run such a package on the host.

- [ ] **surface host-binding inventory and package-mode guidance in discovery output** ([docs/sketch/ja/experiment-selfish.md](./docs/sketch/ja/experiment-selfish.md)): missing members are discoverable one at a time through REPL `:ls`, but neither `minigo help` nor trap guidance explains which packages are host-bound, which members exist, or when `--src` will hit bodiless stdlib declarations. Add a machine-readable inventory or a focused help topic.

- [ ] **storybook Library static export** ([#1498](https://github.com/podhmo/minigo/issues/1498)): `Library` covers the live multi-book server chrome, but there is no multi-book snapshot layout. Design namespaced story/grid output and static asset collision rules, then add the export API and coverage.

- [ ] **field↔comment correspondence surface** (asked on [#741](https://github.com/podhmo/minigo/pull/741); bind path undecided — `inspect` vs elsewhere): `inspect.Comments` enumerates signature comments but go/parser never attaches them to param/result `*ast.Field` nodes (`Field.Doc`/`Field.Comment` stay nil — struct/interface fields do get `Field.Comment`), so `x int, // x is...` / `y /* is */ string` / result-list comments have no field link — positional same-line matching is the only route today (reachable via `inspect.AST`'s `Type.Params` once it lands). Struct/interface fields are partial too: a leading comment lands on `Field.Doc` and a trailing one on `Field.Comment` (the inspect `Field` view exposes `Doc` only), while a comment between name and type (`B /* c */ int`) stays free. A `Field.Comment`-shaped view or a pairing helper that applies the same-line convention would turn the correspondence into real metadata — params, results, and struct/interface fields alike.

- [ ] **settle the shape of `inspect.SearchIn`** ([docs/sketch/ja/experiment-inspect-cold-agent.md](./docs/sketch/ja/experiment-inspect-cold-agent.md) §5): none of the five agents wrote a script with it, so the experiment says nothing about its API. Try it on a real task before calling it stable, and make its documentation reachable from a module that does not require minigo, where both `go doc` and `minigo inspect doc` fail.

- [ ] **more answers for `minigo inspect`** (idea from the same experiment, wait for a second request): the interfaces a type does and does not implement (`impl` the other way round).

- [ ] **an index of dependencies for `minigo inspect`** (idea, deferred): searches parse the source on every run, so the slowest left are those inside a large dependency (`refs --in modernc.org/sqlite modernc.org/libc.TLS`: about 0.2 s). A module in the module cache does not change, so an index keyed by module version, build tags and GOOS/GOARCH would not need invalidation. The current module stays without one.

- [ ] **`inspect`: the type of an expression in a body** ([docs/sketch/ja/exploration-code-navigation.md](./docs/sketch/ja/exploration-code-navigation.md) §5): let scripts ask which type an expression reported by `inspect.Nodes` has, so that they can write searches the commands do not offer.

- [ ] **`minigo run --watch` and `minigo test --watch`** (low priority, [docs/sketch/ja/roadmap-post-v0.1.0.md](./docs/sketch/ja/roadmap-post-v0.1.0.md) §6): rerun on file changes. Start with a full rerun (a small script starts in ~12ms) and consider incremental invalidation later.

- [ ] **examples/unexport: beyond the main module and top-level names** ([examples/unexport/README.md](./examples/unexport/README.md)): the tool rewrites one module and only package-level funcs, types, vars and consts. Remaining: rewriting several modules of a repository in one run (nested modules are only read for references today), and methods/struct fields, which need receiver types that a syntax-only scan does not have.
