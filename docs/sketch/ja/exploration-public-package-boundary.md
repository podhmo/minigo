# 調査: 公開 API と internal パッケージ境界

調査時点: main `21580667`（2026-12-17）。実装は行わず、現状の package 配置、公開面、依存関係、実際の利用例を整理する。

## 結論

1. 現在の top-level package は「利用者に見せたい API」と「interpreter の内部実装」が混在している。特に `runtime` は host 埋め込みに必要な値の契約だけでなく、compiler/VM/型推論/lifecycle 管理の内部 API まで exported になっている。
2. 外部契約として少なくとも残す必要があるのは、root `github.com/podhmo/minigo`、`runtime`、script から real module path で import する `host` / `inspect` / `pkg/importmanager` / `x/storybook/fixture`、利用者向け補助 API の `x/testkit` / `x/storybook` である。
3. `resolve` と `syntax` は内部実装にも使われているが、examples の tooling 側から直接使われている。interpreter 内部だけの部品ではなく、minigo 周辺の source tooling API として公開を認めるのが自然である。ただし現在の exported 面は広いので、公開する意味を持つ型・関数に絞りたい。
4. 機械的に `internal/` へ移せる可能性が高いのは `builtin`、`bytecode`、`compile`、`vm`、`minireflect`、`pkg/astwalk`、`pkg/gentest`、`pkg/locator`、`pkg/modulewalk` である。これらは interpreter または開発用 tooling の内部実装であり、外部利用者向けの公開契約として説明されていない。
5. `index` も概念的には内部実装だが、`inspect` の host 側 API が `*index.Decl` を露出している。先に inspect の low-level escape hatch をどうするか決めないと、internal 化後に「外部から構築できない internal 型を取る公開関数」が残る。
6. package の移動以前に、root API から internal 実装が漏れている箇所がある。代表は `Engine.ReplHooks() *internal/replhooks.Hooks`、`type VetResult = internal/vet.Result`、`type ScriptProfiler = vm.Profiler` である。`vm` を internal 化するなら profiler の型の置き場所も一緒に決める。
7. v0.1.0 の tag はまだない。公開境界を変えるなら、tag 付け前が最もコストが低い。TODO.md の v0.1.0 release blocker にある public-contract 監査と同じ対象として扱うべきである。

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
| `pkg/astwalk` | 42 | 1 | index/inspect/vet 内部 |
| `pkg/gentest` | 297 | 14 | generator test helper |
| `pkg/importmanager` | 262 | 5 | generator + script-visible intrinsic |
| `pkg/locator` | 869 | 21 | resolve/repl の内部実装 |
| `pkg/modulewalk` | 540 | 13 | repl の imports/importers 実装 |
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

### script-visible API

| package | 判断 | 根拠 |
|---|---|---|
| `host` | 公開 | script が real module path で import する stub。internal 化すると script contract が壊れる |
| `inspect` | 公開 | 同上。script と host の両方から使う |
| `pkg/importmanager` | 公開 | `internal/stdlib/importmanager` が `github.com/podhmo/minigo/pkg/importmanager` を script に bind している。host generator も同じ実装を使う。小さいので公開コストは低い |
| `x/storybook/fixture` | 公開 | story は native build と minigo 実行で同じ import path を使う。`ImportPath` が contract として固定されている |

`pkg/importmanager` は interpreter の core API ではないが、script-visible API である以上 internal 化は単純な移動では済まない。internal に実装を移して既存 path に薄い facade を残す選択肢はあるが、exported surface はほぼ同じなので効果は小さい。

## internal に置きたい部分

### 機械的な移動候補

| package | 判断 | 調査結果 |
|---|---|---|
| `builtin` | internal 化候補 | root と `internal/stdlib` だけが使う。外部利用の形がない |
| `bytecode` | internal 化候補 | compiler/VM/runtime の内部表現。`Disasm` は debugging 用で、外部 contract として案内されていない |
| `compile` | internal 化候補 | root/builtin/repl から使う compiler。外部 embedder は直接構築しない |
| `vm` | internal 化候補 | root/builtin/stdlib/replhooks から使う VM。外部 embedder は `Engine` 経由。ただし `ScriptProfiler = vm.Profiler` の扱いを先に決める |
| `minireflect` | internal 化候補 | script の `reflect` facade の実装。script からは `reflect` を import するので、この Go package path は public contract ではない |
| `pkg/astwalk` | internal 化候補 | `index` / `inspect` / `internal/vet` の共有 helper。小さいが minigo API ではない |
| `pkg/gentest` | internal/testutil 候補 | generator の test helper。examples の test から使うだけで、product API ではない |
| `pkg/locator` | internal 化候補 | `resolve` の内部実装。`resolve` の公開 API は `Locator` を直接露出していない |
| `pkg/modulewalk` | internal 化候補 | production code では `repl` だけが使う。`resolve`/`syntax` に依存する内部 tooling である |

これらの移動は import path の機械的な書き換えで済む可能性が高い。ただし次の点は別途確認する。

- `vm` を internal にすると、`minigo.ScriptProfiler` の alias 元が external godoc から辿れない。source 互換は保てても、public contract の説明としては root 側に型を持たせる方がよい。
- `pkg/gentest` を `internal/` に移しても、`github.com/podhmo/minigo/examples/...` は internal visibility 上は parent tree に入る。ただし external user が example を写したときに使えない。example を external user 向けの写し元と考えるなら、test helper の利用は example 側で持たない方がよい。
- `pkg/locator` / `pkg/modulewalk` は `pkg/SOURCE.md` に go-scan からの port とある。再利用可能な一般 library として育てるなら public のままでもよいが、minigo の public API として説明する意思がないなら internal がよい。

### 条件つきの internal 化候補

| package | 判断 | 問題 |
|---|---|---|
| `index` | internal 化したいが API 変更が必要 | `inspect.NewDecl(pkg, *index.Decl)`、`Decl.DeclOf()`、`Package.MatCache` などが露出している。internal へ移すと外部から値を構築できない internal 型が公開 signature に残る |
| `repl` | embedding REPL を support しないなら internal 化候補 | CLI 専用なら public にする必要はない。ただし I7 は `repl` を公開埋め込み API に含めているので、方針変更が必要 |

`index` は package 自体は小さく、責務も明確だが、compiler/runtime/inspect の内部表現である。external tooling が必要とするのは `index` そのものではなく、inspect の view だと考えられる。したがって最終的には internal へ寄せたい。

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
├── x/testkit/                 # experimental public test runner embedding
├── x/storybook/               # experimental public storybook API
├── x/storybook/fixture/       # script/native fixture API
└── internal/
    ├── builtin/
    ├── bytecode/
    ├── compile/
    ├── index/                 # inspect の escape hatch 整理後
    ├── minireflect/
    ├── vm/
    ├── astwalk/               # 旧 pkg/astwalk
    ├── gentest or testutil/   # 旧 pkg/gentest
    ├── locator/               # 旧 pkg/locator
    ├── modulewalk/            # 旧 pkg/modulewalk
    ├── source/ execution/ semantics/ typedef/ hostbridge/ process/ bind/
    ├── stdlib/...
    ├── testrun/ vet/ archcheck/ assetaudit/ replhooks/ spike/
    └── cmd/...
```

`pkg/` に残るのは `importmanager` だけになる。`pkg/` を「何でも公開する場所」とせず、script-visible support package という意味を明記するか、将来的には `importmanager/` に移して path 互換をどうするか決める必要がある。ただし real module path 方針があるので、path 変更は script 側の breaking change である。

## 移行順の提案

### Phase 1: 方針の確定

先に次を決める。

- `repl` は external embedding API か、CLI の内部実装か
- `syntax` / `resolve` は source tooling support API として公開するか
- `runtime` は v0.1.0 で「高度な利用も含む public support」とするか、stable contract を小さく宣言して残りを unstable とするか

この文書の推奨は、現状の examples と I7 を尊重して、`repl` / `syntax` / `resolve` は公開 support として残し、exported surface を縮小する方向である。

### Phase 2: 機械的な internal 化

影響の少ないものから移す。

1. `builtin` → `internal/builtin`
2. `bytecode` → `internal/bytecode`
3. `compile` → `internal/compile`
4. `minireflect` → `internal/minireflect`
5. `pkg/astwalk` → `internal/astwalk`
6. `pkg/locator` → `internal/locator`
7. `pkg/modulewalk` → `internal/modulewalk`
8. `pkg/gentest` → `internal/testutil/gentest` または `internal/gentest`
9. `vm` → `internal/vm`（profiler の型の扱いを決めてから）

移動時は import rewrite だけでなく、`internal/archcheck` の `Rules`、file size budget、docs/ja/minigo-architecture.md の package tree、関連する godoc link を更新する。

### Phase 3: public seam の整理

- `VetResult` を public contract 側へ移す
- `ScriptProfiler` の public contract を決める
- `Engine.ReplHooks` の公開を止めるか、`repl` embedding contract を正式化する
- `inspect` の `index` / `syntax` escape hatch を整理してから `index` を internal 化する

### Phase 4: `runtime` の分割

`runtime` を移動するのではなく、internal implementation API を外へ出さない形にする。

- lifecycle/state mutation を public type の exported method から分離する方向を設計する
- compiler/VM/type inference helper を `internal/typedef`、`internal/execution`、`internal/hostbridge`、または新しい internal support package へ移す
- 外部 embedder が必要とする read/write 操作を `docs/ja/minigo-engine.md` と godoc の正本として揃える

これは破壊的変更を伴うので、v0.1.0 でどこまで行うかは別判断である。少なくとも「stable contract とする symbol」を決めないと、後から exported helper を internal へ移しにくい。

## 却下した案

### root 以外をすべて internal にする

却下。script-visible API は real module path である必要があり、`x/storybook` / `x/testkit` / `runtime` / `resolve` などは外部 consumer が使っている。単純な internal 化は contract を壊す。

### 現状の top-level をすべて公開 API とみなす

却下。`compile` / `vm` / `bytecode` / `minireflect` は外部利用者が直接組み立てる形ではなく、godoc の noise が大きい。exported であることと公開 contract は別である。

### `runtime` を今すぐ複数の public package に分割する

却下。`runtime` は import cycle と型 identity の中心であり、分割は大きな breaking change になる。まず internal implementation API を移し、public contract を絞ってから検討すべきである。

### `pkg/importmanager` も internal にする

却下。script が `github.com/podhmo/minigo/pkg/importmanager` を real module path として import し、internal stdlib binding も同じ path に登録している。facade を残す移動はできるが、exported surface がほぼ変わらないので優先度は低い。

## 残る判断

- `repl` を v0.1.0 の public embedding API に含めるか。含めるなら `ReplHooks` の露出をどう処理するか。
- `syntax` / `resolve` を source tooling support API として明示するか。明示するなら、どの symbol を supported contract とするか。
- `runtime` の public support contract をどこまでにするか。特に `VMCaller`、mutable `Package`、advanced `BuiltinFunc` flags を stable に含めるか。
- `index` の internal 化の前に、`inspect` の low-level constructor/accessor をどの形で残すか。
- `x/` の stability policy をどう書くか。`x` が experimental public であることを README または docs/ja に明記しないと、internal と誤解されやすい。
