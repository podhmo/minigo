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
