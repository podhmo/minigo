# 調査: 公開 API と internal パッケージ境界

調査時点: main `21580667`（2026-12-17）。実装は行わず、現状の package 配置、公開面、依存関係、実際の利用例を整理する。package dependency graph は [package-dependency-graph.md](./package-dependency-graph.md) に分けて記録する。

## 結論

1. 現在の top-level package は「利用者に見せたい API」と「interpreter の内部実装」が混在している。特に `runtime` は host 埋め込みに必要な値の契約だけでなく、compiler/VM/型推論/lifecycle 管理の内部 API まで exported になっている。
2. 外部契約として少なくとも残す必要があるのは、root `github.com/podhmo/minigo`、`runtime`、script から real module path で import する `host` / `inspect` / `pkg/importmanager` / `x/storybook/fixture`、利用者向け補助 API の `x/testkit` / `x/storybook` である。
3. `resolve` と `syntax` は内部実装にも使われているが、examples の tooling 側から直接使われている。interpreter 内部だけの部品ではなく、minigo 周辺の source tooling API として公開を認めるのが自然である。ただし現在の exported 面は広いので、公開する意味を持つ型・関数に絞りたい。
4. ほぼ機械的に `internal/` へ移せる可能性が高いのは `builtin`、`compile`、`minireflect` である。`bytecode` / `vm` / `index` も概念的には内部実装だが、public signature や public type の field に型が露出しているため、移動前に seam を決める必要がある。
5. `pkg/` は一律に internal 化しない。`pkg/gentest` と `pkg/modulewalk` は go-scan reuse 調査で promoted された tooling layer であり、examples や表層走査ツールの共有部品として公開を前提にした痕跡がある。`pkg/locator` / `pkg/astwalk` は public support にするか internal implementation にするかが残る判断である。
6. `index` を internal 化する場合、`inspect` だけでなく `runtime.PackageImage.Index`、`Package.MatCache`、`Package.Member` など runtime 側の露出も問題になる。先に low-level escape hatch をどうするか決めないと、「外部から構築できない internal 型を取る公開関数」が残る。
7. package の移動以前に、root API から internal 実装が漏れている箇所がある。代表は `Engine.ReplHooks() *internal/replhooks.Hooks`、`type VetResult = internal/vet.Result`、`type ScriptProfiler = vm.Profiler` である。`vm` を internal 化するなら profiler の型の置き場所も一緒に決める。
8. v0.1.0 の tag はまだない。公開境界を変えるなら、tag 付け前が最もコストが低い。TODO.md の v0.1.0 release blocker にある public-contract 監査と同じ対象として扱うべきである。

## 調査方法

- 非 test `.go` ファイルを `go/parser` で読み、exported top-level declaration occurrence（型・関数・メソッド・var・const）を数えた。数値は厳密な安定 API 数ではなく、公開面の大きさの目安である。`bytecode` は `Op*` const を個別に数えるため大きく出る。
- module 内 import path から package dependency graph を作り、各 package をどの層が使っているかを見た。
- README、`docs/ja/`、examples、`x/` の利用を確認した。
- 実際の外部 consumer として `podhmo/go-classic-mpa-sample` の `cmd/storybook` を確認した。ここでは root `minigo`、`runtime`、`resolve`、`x/storybook`、`x/testkit` が使われている。

## 判断基準

公開 API は 1 種類ではなく、少なくとも 4 つに分けて考える。

| 種類 | 意味 | 例 |
|---|---|---|
| product API | 利用者に主に使ってほしい入口 | root `minigo`、`inspect`、`x/testkit`、`x/storybook` |
| support API | product API の signature や高度な埋め込みに必要な型。単独で使うこともあるが、第一級の入口ではない | `runtime`、`special`、`resolve`、`syntax` |
| script-visible API | script が real module path で import するもの。gopls/go doc のために実 package が必要 | `host`、`inspect`、`pkg/importmanager`、`x/storybook/fixture` |
| implementation API | interpreter 内部の部品共有のための exported symbol。外部に見せる必要がない | `compile`、`vm`、`bytecode`、`minireflect` など |

判定ルールは次のとおり。

- 外部 consumer や examples が利用し、docs が案内しているものは公開候補とする。
- product API の signature に現れる型は、少なくとも support API として残す。内部化するには API 変更が必要である。
- script から import される path は real module path 方針上、安易に internal へ移せない。internal 化すると script の gopls/go doc と engine の import path が壊れる。
- `x/` は private の意味ではない。実験的な公開 API として扱う。`x/storybook` は実際に外部 consumer があるので、internal ではない。
- examples は canonical implementation-shape catalog なので、examples が直接 import している低層 package は「単なる内部実装」ではなく tooling API 候補として見る。
- internal な実装 package 同士で共有するためだけに exported になっている symbol は、外部公開の理由にならない。

## 公開面の規模

| package | 非 test 行数 | exported declaration occurrence | 現状の主な利用 |
|---|---:|---:|---|
| `.` (`minigo`) | 4,340 | 84 | embedding facade |
| `builtin` | 1,339 | 4 | root/stdlib 内部 |
| `bytecode` | 1,483 | 145 | compiler/VM 内部 |
| `compile` | 11,330 | 13 | root/builtin/repl 内部 |
| `host` | 40 | 6 | script stub |
| `index` | 389 | 20 | compiler/runtime/inspect 内部 |
| `inspect` | 3,379 | 126 | script + host introspection API |
| `minireflect` | 7,304 | 141 | reflect intrinsic 実装 |
| `pkg/astwalk` | 42 | 1 | index/inspect/vet の共有 helper / tooling 候補 |
| `pkg/gentest` | 297 | 14 | generator test harness + FileWriter |
| `pkg/importmanager` | 262 | 5 | generator + script-visible intrinsic |
| `pkg/locator` | 869 | 21 | module/import path locator、resolve/repl の下位実装 |
| `pkg/modulewalk` | 540 | 13 | imports-only repo enumeration tooling / repl |
| `repl` | 4,317 | 42 | REPL frontend |
| `resolve` | 1,023 | 31 | module/package resolution |
| `runtime` | 10,024 | 367 | script 値・host FFI・内部実行表現 |
| `special` | 33 | 2 | special form の型 |
| `syntax` | 1,015 | 28 | parser wrapper/source tooling |
| `vm` | 20,901 | 85 | VM 実装 |
| `x/storybook` | 2,829 | 35 | storybook embedding API |
| `x/storybook/fixture` | 450 | 6 | native/script story fixture |
| `x/testkit` | 93 | 3 | test runner embedding API |

ここから分かるのは、公開 API らしく使われている package より、内部実装 package の方が大きいことである。特に `runtime` / `vm` / `compile` / `minireflect` は、そのまま godoc に出すと利用者が「使ってよいもの」と「interpreter 内部の都合で export されているもの」を区別できない。

## 外部 API として残したい部分

### product API

| package | 判断 | 根拠 |
|---|---|---|
| `github.com/podhmo/minigo` | 公開 | embedding の主入口。`NewEngine`、`Run`、`Call`、`Bind`、`RegisterSpecial`、`WrapFunc`、`ValueOf`、`NewSession` が public contract |
| `inspect` | 公開 | script 側と host 側の introspection API。README と `docs/ja/inspect-api.md` で案内している |
| `x/testkit` | 公開 | `minigo test` の embedding API として明示的に公開した。外部 consumer あり |
| `x/storybook` | 公開（実験的） | 外部 consumer `go-classic-mpa-sample` が preview server と story check に使っている。`x` は experimental public であって internal ではない |
| `repl` | 公開候補 | rearchitecture 計画の I7 で public embedding API に含まれ、package doc も `New` を案内している。REPL embedding を supported use case とするなら残す |

### support API

| package | 判断 | 根拠 |
|---|---|---|
| `runtime` | 公開（大幅に縮小したい） | `Engine.Bind` の `map[string]runtime.Value`、`Call` の引数/戻り値、special form、advanced builtin が必要とする。ただし現状は host exchange contract を大きく超えている |
| `special` | 公開 support | `SymbolID` / `QuotedCall` は special form の contract。小さく、意図が明確 |
| `resolve` | 公開 support（縮小候補） | `WithBuildConfig` / `WithResolver` が signature にある。外部 consumer は `resolve.BuildConfig{Tags: ...}` を使う。`examples/unexport` は `ScanRepo` / `ModulePath` を source tooling として使う |
| `syntax` | 公開 support（縮小候補） | `special.QuotedCall.File`、`Engine.EvalExpr`、`inspect` low-level API に現れる。`examples/unexport` / `examples/minigo-generate` は parser wrapper として直接使う |

`resolve` と `syntax` については、「minigo は source tooling の土台も公開するか」という product 判断が残る。現状の examples は公開している前提に見える。公開しないなら examples は maintainer-only tool として扱うか、`go/parser` 直利用へ戻す必要がある。

### tooling support API

| package | 判断 | 根拠 |
|---|---|---|
| `pkg/gentest` | 公開 support 候補 | package doc と README が generator example 向け test harness + `FileWriter` seam を明示している。`examples/convert-define` の production path も `gentest.WriteFile` を使う。go-scan reuse 調査では promoted だった |
| `pkg/modulewalk` | 公開 support 候補 | package doc が「interpreter ではなく tooling layer」と明示し、go-scan reuse 調査でも採用方向が確定している。現在の主 consumer は `repl` だが、表層走査ツール用の公開部品として扱う根拠がある |
| `pkg/locator` | 要判断 | `resolve` の下位実装だが、module/import path locator として一般用途がある。`resolve` は `locator.ErrBrokenConfig` / `ErrNestedModule` を `errors.Is` 経路で観測可能にしているため、internal 化には error contract の移設または再 export が必要 |
| `pkg/astwalk` | 要判断 | 現状は `index` / `inspect` / `internal/vet` の共有 helper。一方 go-scan reuse 調査では host 側 tooling package の候補だった。consumer-first の方針なら、現状の小さな helper は internal に寄せてもよい |

`pkg/gentest` と `pkg/modulewalk` を internal に移すと、repo 内 examples は import path 上は見えても、external user が examples を写した形では使えない。examples を canonical implementation-shape catalog とする方針とは衝突する。したがってこの調査では両方を公開 tooling support 側に置く。根拠は [`exploration-goscan-reuse--pre-todo.md`](./exploration-goscan-reuse--pre-todo.md) の promoted メモ、`pkg/gentest/README.md`、`pkg/modulewalk` の package doc（"a tooling layer, not part of the interpreter"）である。

### script-visible API

| package | 判断 | 根拠 |
|---|---|---|
| `host` | 公開 | script が real module path で import する stub。static import graph 上は孤立するが、engine が同じ path に intrinsic を bind する設計なので「孤立 = 未使用」ではない。internal 化すると script contract が壊れる |
| `inspect` | 公開 | 同上。script と host の両方から使う |
| `pkg/importmanager` | 公開 | `internal/stdlib/importmanager` が `github.com/podhmo/minigo/pkg/importmanager` を script に bind している。host generator も同じ実装を使う。小さいので公開コストは低い |
| `x/storybook/fixture` | 公開 | story は native build と minigo 実行で同じ import path を使う。`ImportPath` が contract として固定されている |

`pkg/importmanager` は interpreter の core API ではないが、script-visible API である以上 internal 化は単純な移動では済まない。internal に実装を移して既存 path に薄い facade を残す選択肢はあるが、exported surface はほぼ同じなので効果は小さい。

## internal に置きたい部分

### 機械的な移動候補

| package | 判断 | 調査結果 |
|---|---|---|
| `builtin` | internal 化候補 | root と `internal/stdlib` だけが使う。外部利用の形がない |
| `compile` | internal 化候補 | root/builtin/repl から使う compiler。外部 embedder は直接構築しない。`compile.DeferFacts` のような test/debug knob は公開契約に見えない |
| `minireflect` | internal 化候補 | script の `reflect` facade の実装。Go 実装側からは direct import されるが、script が直接 import する path ではない。script source は標準の `reflect` を import し、minigo 実行時だけ同じ import path へ facade が bind される |

これらは import path の機械的な書き換えに近い。ただし root の public signature に直接出ていないことを再確認しながら進める必要がある。

`pkg/gentest` と `pkg/modulewalk` はここに含めない。どちらも現在の主 consumer は少ないが、go-scan reuse 調査で tooling layer として採用され、examples から使う形が意図されている。`pkg/locator` / `pkg/astwalk` は internal に寄せられる可能性があるが、public tooling API にするかどうかの判断が先である。

### 条件つきの internal 化候補

| package | 判断 | 問題 |
|---|---|---|
| `bytecode` | internal 化したいが runtime の seam 整理が必要 | compiler/VM の内部表現。ただし `runtime.Function.Chunk *bytecode.Chunk`、`Package.InstChunk` / `SetInstChunk`、`WrapOp.Op bytecode.BinOp` が public type に露出している。internal 化自体はコンパイルできる場合でも、外部 API として不透明な internal 型が残る |
| `vm` | internal 化したいが profiler の seam 整理が必要 | root/builtin/stdlib/replhooks から使う VM。外部 embedder は `Engine` 経由。ただし `ScriptProfiler = vm.Profiler` が public API なので、profiler 型の置き場所を先に決める |
| `index` | internal 化したいが API 変更が必要 | `inspect.NewDecl(pkg, *index.Decl)`、`Decl.DeclOf()`、`runtime.PackageImage.Index`、`Package.MatCache`、`Package.Member` などが露出している。internal へ移すと外部から値を構築できない internal 型が公開 signature に残る |
| `pkg/locator` | internal 寄せは可能だが error contract の整理が必要 | `resolve` は `locator.ErrBrokenConfig` / `ErrNestedModule` を `errors.Is` で判別できる挙動として扱っている。internal 化するなら `resolve` 側に error を移すか再 export する |
| `pkg/astwalk` | 現状なら internal 寄せ可能だが tooling API 方針が必要 | 現状は `index` / `inspect` / `internal/vet` の共有 helper。将来 tooling API として育てるなら public に残し、そうでなければ internal でよい |
| `repl` | embedding REPL を support しないなら internal 化候補 | CLI 専用なら public にする必要はない。ただし I7 は `repl` を公開埋め込み API に含めているので、方針変更が必要 |

`index` は package 自体は小さく、責務も明確だが、compiler/runtime/inspect の内部表現である。external tooling が必要とするのは `index` そのものではなく、inspect の view だと考えられる。したがって最終的には internal へ寄せたい。`bytecode` も同様で、runtime が必要とするのは compiled chunk の opaque handle であり、opcode surface そのものではない。

## 追加調査: `runtime` / `minireflect` / `host` の利用経路

dependency graph だけでは見えない動的 bind を 2026-12-18 に追確認した。結論として、`runtime` の 2 面性は確認できる。`minireflect` は Go 実装と minigo 実行の両方で使われるが、script 側の利用は import path としてではなく `reflect` への動的 bind 経由である。`host` は static graph 上の孤児だが、設計上の孤児ではない。

### `runtime`: public exchange contract と interpreter implementation が同居している

数量の目安（`go/parser` による exported top-level declaration 数。method は除く）では、`runtime` には 247 個の exported declaration がある。一方、実際の利用はかなり狭い。

- 確認できた外部 consumer `go-classic-mpa-sample/cmd/storybook` は `runtime.Value` だけを使い、それも `Engine.Bind` の `map[string]runtime.Value` のためである。
- examples の production code は 21 symbol / 171 reference だった（単純な selector 数）。使われているのは `Value`、`NIL`/`Nil`、`Tuple`、`GoValue`、`Named`、`UConst`、`DeepUnwrap`、`ErrorOf`、`Trap`、advanced builtin の `VMCaller`/`BuiltinFunc`/`Task`、special form の `SymbolID`/`QuotedCall`/`SpecialContext`/`Package` などである。
- 同じ数え方でも `repl` は 38 symbol / 266 reference、`x` は 17 symbol / 54 reference、`inspect` は 12 symbol / 105 reference を使う。`repl` は表示や session 操作のために `PackageImage`、reference 型、spelling helper、typ equality まで踏み込んでおり、host embedder の最小契約より内部寄りである。

したがって `runtime` には少なくとも 2 つの側面がある。

1. **host exchange contract**: script 値、bind シンボル、special form、error/trap、host callback との境界。examples と外部 consumer が使うのは主にこちら。
2. **interpreter implementation contract**: package lifecycle、type identity/inference、compiler/VM の chunk/cache、memory representation、method set/cache 制御。`compile` / `vm` / `builtin` / `internal/hostbridge` / `repl` が使うのは主にこちら。

現状では root `minigo` だけで公開面を済ませることはできない。`Engine.Bind`、`Engine.Call`、`Engine.Package`、`RegisterSpecial`、`WithTracebackMode` などの signature に `runtime` の型が直接出ているからである。ただし設計方向としては、基本的な embedding は root package に寄せられる可能性が高い。`ValueOf` / `WrapFunc` / `HostTypeOf` / `Result.As` は既に root にあり、`Value`・`Package`・`BuiltinFunc`・`TypeDef` など少量の alias または root-owned type があれば、`go-classic-mpa-sample` のような通常の `Bind` 利用は `runtime` を直接 import せずに書ける。

一方で、examples の advanced embedding は `VMCaller`、`BuiltinFunc`、goroutine handle の `Task`、special form context、mutable `Package` に到達している。したがって「`runtime` を完全に隠して root だけにする」という結論は現在の利用実態に合わない。現実的なのは、root が基本利用を覆い、`runtime` は高度な embedding support として小さく残し、implementation contract を internal へ移す三分割である。

この分割は既存設計とも一致する。`special` の package doc は、value を持たない `SymbolID` / `QuotedCall` だけを `special` に置き、`SpecialFunc` / `SpecialContext` は runtime value に依存するため `runtime` に残っていると明示している。つまり現状でも public contract を小さく切りたい一方、import cycle のために runtime 側へ残らざるを得ない部分がある。

### `minireflect`: 使われるのは両経路だが、script-visible path としては使われない

`minireflect` の direct Go import は production で次の 8 package に限られる。

- root `.`（`minigo_reflect.go` の hook 配線）
- `builtin`
- `internal/hostbridge`
- `internal/stdlib/fmt`
- `internal/stdlib/reflect`
- `internal/stdlib/reflectlite`
- `internal/stdlib/slices`
- `internal/stdlib/unsafe`

一方、testdata/examples で `github.com/podhmo/minigo/internal/minireflect` を直接 import する Go source は 0 件だった。script 側は標準の `reflect` を import する。`reflect` の import は testdata/examples に 249 ファイルあり、代表的な script-visible use は十分にある。

実行時経路は次のとおり。

- `stdlibreg.go` が `reflect` に `stdreflect.Install(e.bindBound, e.reflectHooks())` を登録する
- `internal/stdlib/reflect` が `minireflect.Symbols(hooks)` を `reflect` import path に bind する
- `internal/stdlib/reflectlite` と `internal/stdlib/unsafe` の installer も同じ hooks/facade を使う
- script の `reflect.Value` / `reflect.Type` の concrete value として `RValue` / `RType` が動く

つまり、minigo 実行系でも使われているのは確かだが、それは `github.com/podhmo/minigo/internal/minireflect` という public module path の利用ではない。gopls/go doc 側は標準 library の `reflect` を見て、minigo 実行時だけ facade に差し替わる。これは `host` スタブと同じく「静的には正しい Go、実行時は別実装」のパターンであり、`minireflect` 自身を public にしておく必要はない。

残る caveat は、script の `reflect.Value` が host 側へ出たときに concrete type が `*minireflect.RValue` であるため、external embedder が implementation detail に type assert できることである。ただし確認した external consumer にはその利用がなく、package doc も embedder 向けの一般 API としてではなく minigo の reflect facade 実装として書かれている。v0.1.0 前に stable API と宣言しない限り、`internal/minireflect` 化でよいという結論は変わらない。

### `host`: static graph では孤児だが、設計上は孤児ではない

`host` は package dependency graph 上では inbound/outbound の module-internal edge を持たない。これは事実である。ただし未使用を意味しない。次の 3 点で、静的 import graph に現れない script-visible contract になっている。

- `host/host.go` は `panic("minigo intrinsic")` の stub だけを持ち、gopls/gofmt/goimports のために real module path として存在すると明記している
- `selfbindreg.go` が `github.com/podhmo/minigo/host` を登録し、`internal/stdlib/host` が同じ path に intrinsic table を bind する
- `testdata/hostpkg/main.go` が実際に `github.com/podhmo/minigo/host` を import し、`TestHostStubPackage` が stub body ではなく intrinsic が呼ばれることを確認している

実装側の `internal/stdlib/host` も stub package を Go import せず、path 文字列だけで bind する。したがって static graph では常に孤立して見える。`host` は「孤児なのではないか」ではなく、「動的 bind でしか接続されない public stub」として扱うべきである。少なくとも script から import される stub package は public に残す、という判断は `host`・`inspect`・`pkg/importmanager`・`x/storybook/fixture` で一貫させたい。

この種の edge は dependency graph に現れない。graph を設計判断に使うときは、static import edge と runtime registration edge を区別する必要がある。

## 現状の internal/ の評価

2026-11 rearchitecture で置かれた package は、概ね正しく internal にある。

| package | 評価 |
|---|---|
| `internal/source` | parse/index cache、PackageImage 周辺の内部実装。internal でよい |
| `internal/execution` | lifecycle state machine、intern、special registry。internal でよい |
| `internal/typedef` | TypeID/dispatch の内部実装。internal でよい |
| `internal/semantics` | declaration query service。internal でよい |
| `internal/hostbridge` | reflect/host marshaling。internal でよい |
| `internal/process` | goroutine/deadlock/process model。internal でよい |
| `internal/bind` | stdlib bind 環境。internal でよい |
| `internal/stdlib/**` | stdlib intrinsic の実装。internal でよい |
| `internal/namesuggest` | error path の候補表示。internal でよい |
| `internal/assetaudit` | opt-in asset audit。internal でよい |
| `internal/archcheck` / `internal/cmd/*` | repository maintenance tool。internal でよい |
| `internal/vet` | checker 実装。internal でよい。ただし `Result` が public alias として漏れている |
| `internal/testrun` | `minigo test` / `x/testkit` の実装。public facade の背後なので internal でよい |
| `internal/replhooks` | REPL 専用の内部 seam。置き場としては internal だが、root の public method から見えている点が問題 |
| `internal/spike` | rearchitecture 計測用。internal だが、恒久 API ではないので removal 条件を持たせたい |

問題は「internal にあること」自体より、internal な型が公開 contract に混入していることである。

## 公開 API への内部実装の混入

### `Engine.ReplHooks` が internal type を返す

`replhooks.go:17` の `func (e *Engine) ReplHooks() *replhooks.Hooks` は、internal package の `*internal/replhooks.Hooks` を返す。`repl` package が engine の内部状態へアクセスするための seam だが、Go の方法上は external user もこの method を呼べる。

選択肢:

1. `repl` を公開 embedding API として残し、`ReplHooks` を安定 API とは別の仕組みに置き換える。たとえば `repl` が必要とする操作を小さな public interface に分ける。
2. `repl` を internal/CLI 専用にし、REPL embedding は contract から外す。`ReplHooks` も公開面から消せる。
3. 現状を「unstable internal escape hatch」として明記し、v0.1.0 の stable contract から除外する。

調査上は 1 が理想だがコストが高い。v0.1.0 を優先するなら 3 を明示し、後で 1 に移行するのが現実的である。2 は I7 の方針変更になる。

### `VetResult` が internal implementation type の alias

`minigo.go:411` の `type VetResult = internalvet.Result` は、internal package の型を public API に使っている。利用者は `internal/vet` を import できないが、`VetResult` の field や method には触れられる。これは alias のテクニックとしては動くが、型の identity と godoc が内部実装に結び付く。

`Result` は public contract なので、root package か小さな public package に定義を移し、`internal/vet` は scanner 実装だけを持つ形がよい。

### `ScriptProfiler` が VM implementation type の alias

`minigo.go:261` の `type ScriptProfiler = vm.Profiler` は、VM の実装型を root API に露出している。`vm` を internal へ移しても `minigo.ScriptProfiler` の綴り自体は残せるが、型の説明と identity は internal implementation に結び付く。

profiler を public contract にするなら、profile format/write API だけを root か public support package に置き、VM 側は内部実装にする。contract にしないなら option と constructor も含めて見直す。

### `inspect` が low-level の `index` / `syntax` を露出する

- `inspect.NewDecl(pkg, d)` は `*index.Decl` を取る（`inspect/inspect.go:98`）
- `inspect.NewFile(pkg, sf)` は `*syntax.File` を取る（`inspect/inspect.go:200`）
- `File.SyntaxFile()` は `*syntax.File` を返す（`inspect/inspect.go:2653`）
- `Decl.DeclOf()` は `*index.Decl` を返す（`inspect/inspect.go:2660`）

これらは examples/convert-define が実際に使っているので、単に消せるものではない。特に `NewDecl` は script function declaration を inspect view に変換するのに使われている。`index` を internal にするなら、inspect 側に「view 構築用の公開入力」を別途設計する必要がある。

### root API が `syntax` と `resolve` を露出する

- `Engine.EvalExpr` は `*syntax.File` を取る（`eval.go:15`）
- `WithBuildConfig` は `resolve.BuildConfig` を取る（`minigo.go:197`）
- `Engine.WithResolver` は `resolve.Resolver` を取る（`minigo.go:903`）

`syntax` / `resolve` を internal にすると、これらの高度な API は外部から使いにくくなる。`EvalExpr` は REPL/special form の内部協調用なので public contract から外す選択肢もあるが、`BuildConfig` と `Resolver` は利用者が build tags/custom resolution を制御する有意な extension point である。

## `runtime` の問題

`runtime` は internal に移せない。`Engine.Bind`、`Engine.Call`、`RegisterSpecial`、examples の special form、advanced builtin が直接必要とする。問題は package の存否ではなく、exported surface の混在である。

現状でも public type が内部実装 package の型を持っている。

- `runtime.PackageImage.Index` は `*index.Index`
- `runtime.Function.Chunk` は `*bytecode.Chunk`
- `runtime.Package.InstChunk` / `SetInstChunk` は `*bytecode.Chunk` を返し/受け取る
- `runtime.WrapOp.Op` は `bytecode.BinOp`
- `runtime.PackageInstance.Specials` は `*internal/execution.Registry[...]`

したがって `bytecode` や `index` の internal 化は、単なる directory 移動ではなく runtime の public data model をどう見せるかの問題でもある。`Specials` のように既に internal type を抱えている field は、public contract から外すか public な registry interface/value に置き換える対象である。

外部 contract として残す意味が強いもの:

- 値と container: `Value`、`Nil`/`TypedNil`/`IfaceNil`、`Named`、`Cell` と reference 型、`Struct`、`Slice`、`Map`、`Chan`、`Tuple`、`Iterator`
- host exchange: `GoValue`、`BuiltinFunc`、`Unwrap`、`DeepUnwrap`、`ErrorOf`、`Value` の copy/reference 操作
- 型と package の read model: `TypeDef`、`Package`、`State`、必要な kind/constants
- エラー: `Panic`、`Trap`、panic/trap の判別に必要な型
- special form: `SpecialContext`、`SpecialFunc`、`SymbolID`/`QuotedCall` alias
- callback 能力: `VMCaller` またはその分割後の capability interface

内部へ寄せたいものの例:

- package lifecycle 操作: `MarkIndexed`、`FinishIndexing`、`CompleteIndexing`、`FailLoad`、`MarkHostReady`、`SetInferred`、`SetInstChunk`、`SetSpecialized`
- generic instantiation cache: `InstKey`、`InstCacheKey`、`SpecKey`、`AppendTypeKey`
- compiler/VM の型推論と判定: `Inferer`、`CoreTypeExpr`、`SigTypEq`、`SigIdentical`、`ShapeEq`、method set cache 周辺
- spelling/display の内部 helper: `TypSpelling`、`TypGoSpelling`、`DisplayName`、`TypLenName` など
- array length folding: `FoldedArrayLen`、`FoldArrayLen`、`ArrayLenExpr`
- VM メモリ表現の helper: `GrowSliceCap`、synthetic import registry、cache reset/eviction 系

これらは host embedder が安全に使う API ではなく、compiler/runtime/vm/stdlib 間の共有 API である。`runtime` の外に `internal/runtimex` のような implementation support package を置くか、`internal/typedef` / `internal/hostbridge` / `internal/execution` へ責務ごとに移すのが自然である。

ただし `runtime.Package` や `runtime.TypeDef` の exported method/field は、package を移動するだけでは隠せない。読み取り専用の public view と mutable な internal implementation を分ける必要がある。これは package 移動より大きな設計作業である。

## 推奨する target layout

公開 API を support 込みで残す方向なら、最終形は次の形である。

```text
minigo/
├── minigo.go ...              # product API: Engine/Session/Run/Bind/...
├── inspect/                   # product + script-visible introspection API
├── host/                      # script-visible host stub
├── runtime/                   # support: host exchange / value / error contract（縮小）
├── special/                   # support: SymbolID / QuotedCall
├── resolve/                   # support: package resolution / build config（縮小）
├── syntax/                    # support: source parsing wrapper（公開するなら縮小）
├── repl/                      # embedding REPL を support するなら public、しなければ internal
├── pkg/importmanager/         # script-visible codegen utility
├── pkg/gentest/               # tooling support: generator test harness / FileWriter
├── pkg/modulewalk/            # tooling support: imports-only repo enumeration
├── pkg/locator/               # public support とするなら残す。internal なら error seam を移す
├── x/testkit/                 # experimental public test runner embedding
├── x/storybook/               # experimental public storybook API
├── x/storybook/fixture/       # script/native fixture API
└── internal/
    ├── builtin/
    ├── compile/
    ├── minireflect/
    ├── bytecode/              # runtime の chunk seam 整理後
    ├── index/                 # inspect/runtime の escape hatch 整理後
    ├── vm/                    # profiler seam 整理後
    ├── astwalk/               # public tooling API にしないなら旧 pkg/astwalk
    ├── locator/               # public support にしないなら旧 pkg/locator
    ├── source/ execution/ semantics/ typedef/ hostbridge/ process/ bind/
    ├── stdlib/...
    ├── testrun/ vet/ archcheck/ assetaudit/ replhooks/ spike/
    └── cmd/...
```

`pkg/` は「何でも公開する場所」ではなく、script-visible utility と source/tooling support API の置き場所として意味づけする。`pkg/importmanager` は script-visible なので path 変更は script 側の breaking change である。`pkg/gentest` / `pkg/modulewalk` は examples や host tooling から使う public support として残す方向が既存ドキュメントと整合する。`pkg/locator` / `pkg/astwalk` だけは public support にするか internal implementation にするかを個別に決める。

## 移行順の提案

### Phase 1: 方針の確定

先に次を決める。

- `repl` は external embedding API か、CLI の内部実装か
- `syntax` / `resolve` は source tooling support API として公開するか
- `pkg/locator` / `pkg/astwalk` は public tooling support にするか、internal implementation にするか
- `runtime` は v0.1.0 で「高度な利用も含む public support」とするか、stable contract を小さく宣言して残りを unstable とするか

この文書の推奨は、現状の examples と I7 を尊重して、`repl` / `syntax` / `resolve` は公開 support として残し、exported surface を縮小する方向である。`pkg/gentest` / `pkg/modulewalk` も public tooling support として残し、`pkg/locator` は `resolve` の下位実装として internal 寄せ、`pkg/astwalk` は利用者が増えるまで internal 寄せでよいと考える。

### Phase 2: 機械的な internal 化

影響の少ないものから移す。

1. `builtin` → `internal/builtin`
2. `compile` → `internal/compile`
3. `minireflect` → `internal/minireflect`

移動時は import rewrite だけでなく、`internal/archcheck` の `Rules`、file size budget、docs/ja/minigo-architecture.md の package tree、関連する godoc link を更新する。

### Phase 3: public seam の整理

- `VetResult` を public contract 側へ移す
- `ScriptProfiler` の public contract を決める
- `Engine.ReplHooks` の公開を止めるか、`repl` embedding contract を正式化する
- `runtime` の `bytecode` / `index` / `internal/execution` を含む public field/method を縮小する方針を決める
- `inspect` の `index` / `syntax` escape hatch を整理する
- `pkg/locator` を internal にするなら、`ErrBrokenConfig` / `ErrNestedModule` の判別 contract を `resolve` 側へ移す

### Phase 4: seam 解決後の internal 化

1. `vm` → `internal/vm`（profiler seam 後）
2. `bytecode` → `internal/bytecode`（runtime seam 後）
3. `index` → `internal/index`（inspect/runtime seam 後）
4. `pkg/astwalk` → `internal/astwalk`（public tooling API にしない場合）
5. `pkg/locator` → `internal/locator`（public support にしない場合）

`pkg/gentest` / `pkg/modulewalk` は移さない。`pkg/importmanager` も script-visible contract なので移さない。

### Phase 5: `runtime` の分割

`runtime` を移動するのではなく、internal implementation API を外へ出さない形にする。

- lifecycle/state mutation を public type の exported method から分離する方向を設計する
- root `minigo` が基本 embedding を覆う公開面を決める。少なくとも `Value`、`Package`、bind 用の値型、結果 decoding、エラー判別を alias/root-owned type/helper のどこに置くかを決める
- compiler/VM/type inference helper を `internal/typedef`、`internal/execution`、`internal/hostbridge`、または新しい internal support package へ移す
- 外部 embedder が必要とする read/write 操作を `docs/ja/minigo-engine.md` と godoc の正本として揃える

これは破壊的変更を伴うので、v0.1.0 でどこまで行うかは別判断である。少なくとも「stable contract とする symbol」を決めないと、後から exported helper を internal へ移しにくい。

## 却下した案

### root 以外をすべて internal にする

却下。script-visible API は real module path である必要があり、`x/storybook` / `x/testkit` / `runtime` / `resolve` などは外部 consumer が使っている。単純な internal 化は contract を壊す。

### 現状の top-level をすべて公開 API とみなす

却下。`compile` / `vm` / `bytecode` / `minireflect` は外部利用者が直接組み立てる形ではなく、godoc の noise が大きい。exported であることと公開 contract は別である。

### `pkg/` をまとめて internal にする

却下。`pkg/importmanager` は script-visible contract であり、`pkg/gentest` / `pkg/modulewalk` は tooling support として公開する根拠がある。`pkg/locator` / `pkg/astwalk` は internal 寄せの余地があるが、個別判断である。

### `runtime` を今すぐ複数の public package に分割する

却下。`runtime` は import cycle と型 identity の中心であり、分割は大きな breaking change になる。まず internal implementation API を移し、public contract を絞ってから検討すべきである。

### `pkg/importmanager` も internal にする

却下。script が `github.com/podhmo/minigo/pkg/importmanager` を real module path として import し、internal stdlib binding も同じ path に登録している。facade を残す移動はできるが、exported surface がほぼ変わらないので優先度は低い。

## 残る判断

- `repl` を v0.1.0 の public embedding API に含めるか。含めるなら `ReplHooks` の露出をどう処理するか。
- `syntax` / `resolve` を source tooling support API として明示するか。明示するなら、どの symbol を supported contract とするか。
- `pkg/locator` / `pkg/astwalk` を public tooling support にするか。internal にするなら、locator error contract をどこへ移すか。
- `runtime` の public support contract をどこまでにするか。特に `VMCaller`、mutable `Package`、advanced `BuiltinFunc` flags を stable に含めるか。
- `index` の internal 化の前に、`inspect` と `runtime` の low-level constructor/accessor/field をどの形で残すか。
- `x/` の stability policy をどう書くか。`x` が experimental public であることを README または docs/ja に明記しないと、internal と誤解されやすい。
