# 計画: v0.1.0 前の公開/internal package 境界

調査は [exploration-public-package-boundary.md](./exploration-public-package-boundary.md)。この文書はその残る判断を確定し、今回実装する移行の順序を決める。

## 決定

### package の公開分類

- `repl` は public embedding API として残す。`repl.New` で interactive session を埋め込む形は v0.1.0 の contract に含める。
- `syntax` / `resolve` は source tooling support API として公開する。`special.QuotedCall`、`Engine.EvalExpr`、`WithBuildConfig`、examples の source tooling がこれを前提にする。
- `pkg/gentest` / `pkg/modulewalk` は tooling support API として公開する。
- `pkg/locator` も tooling support API として公開する。`pkg/modulewalk.Options.Locator` が public signature に現れ、`resolve` の error contract も locator の sentinel error を使う。internal 化には modulewalk/resolve の API 変更が必要なので、low-risk な internal 化候補ではない。
- `pkg/astwalk` は source tooling helper として公開する。小さく、public な `syntax`/`inspect` 系 tooling と同じ利用面に置く。
- `runtime` は public support API として残す。v0.1.0 の stable contract は host exchange、値/container、error/trap、special form、advanced embedding (`VMCaller` / `BuiltinFunc` / `Task`) を中心に据える。compiler/VM/type inference/lifecycle mutation の exported helper は implementation API であり、stable contract には含めない。強制は今後の runtime 分割で行う。
- `x/` は experimental public API とする。internal ではないが、`x/testkit` / `x/storybook` は v0.1.0 の stable core には含めない。

### internal 化する package

今回は利用者が直接組み立てる形ではなく、script-visible path でもない次の 3 package を internal に移す。

1. `builtin` → `internal/builtin`
2. `compile` → `internal/compile`
3. `minireflect` → `internal/minireflect`

`bytecode` / `vm` / `index` は今回移さない。`runtime` の public field/method、`inspect` の low-level constructor/accessor、profiler seam に露出しているため、移動には別の API 設計が必要である。

### public seam

- `VetResult` は root `minigo` package が所有する public contract にする。`internal/vet` は scanner 実装へ寄せる。
- `ScriptProfiler` は root `minigo` package が所有する public type にする。VM 内の profiler 実装は wrapper の内部実装として隠す。
- `repl` embedding は public に残すが、`Engine.InternalReplHooks` は REPL frontend 専用の unstable implementation seam とし、v0.1.0 の stable contract から外す。小さな backend interface への置き換えは別途設計する。今回少なくとも名称と文書で内部用であることを明示する。

## 実装順

package 境界と seam を混ぜないため、コミットは次の単位に分ける。

1. この決定記録
2. `builtin` の internal 化
3. `compile` の internal 化
4. `minireflect` の internal 化
5. `VetResult` の所有者移動
6. `ScriptProfiler` の root-owned type 化
7. `ReplHooks` seam の明示
8. TODO と公開境界ドキュメントの更新

## 却下した案

### `repl` を internal にする

却下。I7 で embedding API として扱われ、package 自体も `New` による埋め込みを前提にしている。今回 internal にすると CLI 専用化になり、後で public API を再設計するコストが高い。ただし `ReplHooks` を stable API にしないことで、現状の内部構造への結合は contract から外す。

### `pkg/locator` を internal にする

却下。`pkg/modulewalk.Options.Locator` と `resolve` の error contract が露出している。internal にするには locator error の再定義と modulewalk option の再設計が必要で、`builtin`/`compile`/`minireflect` のような機械的移動ではない。tooling support API として残す方が境界として明快である。

### `runtime` を今回分割する

却下。`runtime` は import cycle と型 identity の中心であり、compiler/VM/type inference helper を分けるには read model と mutable implementation の分割が必要である。今回は stable contract の範囲を決め、強制は後続作業に送る。

## 続編: v0.1.0 前の runtime implementation 分離

前回は「強制は後続作業」としたが、これは post-v0.1.0 の改善ではなく v0.1.0 の公開契約を確定する前の必須作業として扱う。stable contract の範囲は前回の決定を維持し、host exchange、値/container、error/trap、special form、advanced embedding に限定する。

### runtime exported helper の inventory と分類

調査は `go doc -all github.com/podhmo/minigo/runtime` と各 helper の参照先で行った。分類は stable contract に残すか、interpreter implementation として internal 側へ移すか、重複した公開 facade を廃止するかの 3 種類である。

- public contract に残すもの: `Value` と各 container (`Cell` / `Slice` / `Map` / `Struct` / `Chan` / `Tuple` / iterator 関連)、`Named` / `TypedNil` / `IfaceNil` / `GoValue`、copy/reference/unwrapping/keying (`Copy` / `Deref` / `SetRef` / `Unwrap` / `DeepUnwrap` / key helpers)、`Panic` / `Trap` / error 型、special form の `SymbolID` / `QuotedCall` / `SpecialFunc` / `SpecialContext`、advanced embedding の `VMCaller` / `ScriptCaller` / `BuiltinFunc` / `Task`、およびこれらの signature に必要な `Package` / `PackageImage` / `TypeDef` / `Function` の read model。
- internal へ移すもの: package lifecycle mutation (`CompleteIndexing` / `FailLoad` / `MarkHostReady` / init/const bootstrap 制御)、member materialization と lifecycle を繋ぐ `Member` / `MemberV` / `MatCache`、generic instantiation cache (`InstKey` / `AppendTypeKey` / `InstChunk` / `Inferred` / `Specialized` 系)、type inference (`Inferer` / core-type helpers)、type identity/spelling/assignability/conversion judgment (`TypIdentical` / `SigTypEq` / `TypSpelling` / `TypGoSpelling` / `DisplayName` / `ConvertibleTo` 系)、array-length folding (`EllipsisLen` / `FoldArrayLen` / `ArrayLenExpr` 系)、synthesized import registry、method/interface cache invalidation、typedef cache mutation。いずれも compiler、VM、hostbridge、minireflect、REPL completion が使う implementation detail であり、host embedding の安定 contract ではない。
- 廃止するもの: low-level implementation package をそのまま公開する escape hatch。具体的には `PackageImage.Index` の `*index.Index`、`Function.Chunk` の `*bytecode.Chunk`、materialization/inspect/REPL hook signature の `*index.Decl`、VM hook signature の `*bytecode.Chunk` を、runtime が所有する opaque handle へ置き換える。opaque handle の実体は internal implementation だけが復元できる。公開 API から低級型を消すための仕組みであり、mutation API は増やさない。package read model に必要な enumerate/lookup だけは runtime 所有の read-only helper (`IndexFuncNames` / `LookupIndexedDecl` / `IndexedDeclFunc`) として公開する。

### 実装方針

1. 現在の runtime implementation は `internal/runtime` へ移し、public `runtime` は stable contract を再 export する薄い facade にする。alias によって値 identity を保つため、host exchange の値を wrapping/unwrapping で往復させない。
2. implementation 側に残る exported method のうち lifecycle/cache mutation は method から外し、`internal/runtime` または更に小さな internal package の手続きにする。public facade はそれらを再 export しない。
3. `bytecode` / `vm` / `index` を internal へ移す前に、runtime/inspect/REPL/profiler/VM wiring の public signature から低級型を外す。implementation package 同士は internal で concrete type を使ってよい。
4. `inspect` は script-facing API を維持し、`NewDecl` / `NewFile` のような低級 constructor は public contract ではなく internal wiring として扱う。必要なら signature を opaque handle へ寄せる。
5. 各段階で `make format` / `make lint` / `make test` / `go run ./internal/cmd/archcheck` / `make simcheck` を通し、意味単位でコミットを分ける。


### 実装結果

- runtime implementation は `internal/runtime` に移し、public `runtime` は alias + forwarding function の facade にした。mutable lifecycle、member materialization、generic instantiation cache、type inference/spelling、array folding、typedef/UConst cache は facade から外した。alias で隠せない method は `internal/runtime` の package function へ移した。
- `PackageImage.Index`、`Function.Chunk`、inspect/materialize hook の declaration は opaque handle (`PackageIndex` / `CompiledChunk` / `IndexedDecl`) になった。internal implementation だけが `ConcreteIndex` / `ConcreteChunk` / `ConcreteDecl` で実体へ戻る。external consumer は read-only helper または inspect API を使う。
- `bytecode` / `vm` / `index` は `internal/bytecode` / `internal/vm` / `internal/index` に移した。REPL hooks と VM wiring は internal seam のまま残し、`Engine.InternalReplHooks` の narrow backend 化は post-v0.1.0 の残件とする。

### 却下した案（続編）

#### public runtime を newtype wrapper にする

却下。script value は `any` を介して `*TypeDef` / `*Package` / `*Function` をそのまま流通する。boundary で wrapper に詰め替えると identity、method dispatch、generic cache、host pass-through が壊れる。型は alias で共有し、公開する symbol 集合だけを facade で絞る。

#### implementation helper を exported method のまま残す

却下。public facade が型を alias する以上、method は package の再 export 制御だけでは隠せない。lifecycle mutation と cache mutation は method ではなく internal package の手続きに移す。
