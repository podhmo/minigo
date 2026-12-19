# Open questions（未決事項）

作業セッションだけでは決められなかった判断を置く場所。1 項目 1 問とし、何がブロックされているか、選択肢、誰が決めるかを書く。判断が付いた項目と明示的に延期が決まった項目は open な問いとして残さず、参照用の「判断済み」に畳む。

## 判断済み（参照用）

### src-netip: bound-mode-only の stdlib package は `--src` で動かせるか？

`net/netip` を `ModeSource` で読むと package init が unsafe 依存の interning 経路に入り、member call は `cannot use interface value as EmptyInterface` 系の trap になる。中心にあるのは `unique.Make` ベースの interning で、その実装は compiler intrinsic の `abi.TypeFor` と `unsafe.Pointer` による reinterpretation に依存する。

これらは bind も source interpretation もできない。intrinsic には実行できる本体がなく、unsafe aliasing は interpreter の value model に載らない。bound `netip` は動くので、問題は source mode の parity だけである。

選択肢:

- interpreter 側に `unique.Make` / `abi.TypeFor` 用の intrinsic を用意する（asmimpl に似た、package ごとの escape hatch。ただし generics 用）
- `net/netip` は policy として bound-only と宣言し、`--src` は非対応と明記する（bound path は既に動く）
- source mode に一般的な `unsafe.Pointer` モデルを入れる。ただし pointer reinterpret cast の interpreter model が必要になり、かなり大きい

**判断済み: v0.1.0 では `net/netip` を bound-only とし、`--src net/netip` は unsupported として明記する。post-v0.1.0 の調査課題とし、限定的 intrinsic / policy 固定 / general unsafe model のどれにするかは今は決めない。** `--src net/netip` は source init で再現する。bound `netip` は引き続き parity path。

### readfile-mem: どの slice model で os.ReadFile のメモリ差を埋めるか？

script の `[]byte` は 1 要素ごとに 16 バイトの `runtime.Value` を持つため、32 MB の `os.ReadFile` は RSS が約 560 MB まで膨らむ（issue #950）。再計測でも、20×1MB の `os.ReadFile` + `string(b)` 合計が minigo で約 170ms、`go run` で約 6ms だった（TODO.md の記録）。候補は 2 つあり、どちらにも実コストがある。

- host の `[]byte` を backing にした compact `[]byte`。script が書き込んだときだけ要素 cell を materialize する。index / len / cap / append / copy / range / spread に対応するため、多数の `.Elems` 参照箇所に lazy element ops が必要
- 結果を `*runtime.GoValue` に box し、`string(b)` に fast path を入れる。ただし boxing だけでは `b...`、`copy`、`[]byte(b)`、`slices.*` が壊れ、個別の special case が増え続ける

**判断済み: v0.1.0 では slice model を変えず、README の performance note と `strings.Builder` / `io.Copy` workaround を release contract とする。post-v0.1.0 は計測と memory model design investigation から始める。** compact/lazy slice と `GoValue` fast path はその調査で比較する。局所的な修正ではない。

PR [#1438](https://github.com/podhmo/minigo/pull/1438) は compact 案を段階導入する方向を推している。まず read-only compact byte slice を用意し、write 時に materialize し、その後に append / copy / write を native 化する段階案。ただしこれは推奨であって決定ではない。`.Elems` 直接参照は test を除く `.go` ファイルで約 363 箇所あるため、アクセサへの機械的置換コストもトレードオフに含める。

### check-command: deep trap 列挙は `minigo check` にするか `vet --deep` にするか？

`minigo vet` は既に未登録 stub call と performance hint を出すが、関数本体を eager compile まではしない。deep checker なら、対象 package だけを strict lazy compilation で compile し、埋め込まれた `OpTrap` の位置を `file:line:col` として列挙できる。`WithStrictLazyCompile` は既にあるので、欠けているのはコンパイル能力ではなく公開コマンド形と報告 contract。import 先までは eager load しない。価値自体はあると考えているが、コマンド形と public contract が未決定。

選択肢:

- 独立した `minigo check` コマンドを追加し、`--json` も出す
- 静的解析の入口を 1 つに保ち、`minigo vet --deep` にする
- gopls/editor に任せ、vet は minigo 固有の host boundary の間違いに絞る

**判断済み: v0.1.0 には含めない。post-v0.1.0 は「どの問題を解くのか」の整理と prototype 調査が先で、最終形は `minigo vet --deep` 寄りだが確定ではない。** `docs/sketch/ja/improvement-ideas.md` の F1 はこの問題整理から再評価する。

### perf-gate: どの性能契約を CI で強制するか？

repository には benchmark があるが、継続的な performance gate はない。PR #1438 の案は、小さな代表 benchmark suite を `benchstat` で比較し、起動時間だけは product pitch の中心なので hard gate にするもの。ただし CI コストと noise 許容値は未決定。

選択肢:

- 起動時間だけを gate し、他の benchmark は informational にする
- 小さな benchmark set を CI で実行し、閾値を超えた悪化を PR にコメントするが fail はしない
- CI performance check は入れず、個別 optimization PR に測定を添える運用を続ける

**判断済み: v0.1.0 の release contract には含めない。CI gate 作成は TODO の課題として残し、代表 benchmark と noise 特性の調査後に hard gate / informational report / 現行運用を選ぶ。** `docs/sketch/ja/improvement-ideas.md` の P5 はこの調査で再評価する。

### typed-call-api: `RunResult.As` のある今、`CallAs[T]` は必要か？必要なら変換 contract をどうするか？

`Engine.Call` は `runtime.Unwrap(r)` を返す。さらに `RunResult` / `Result.As` は既に public API としてあり、scalar は reflect assign、script struct/slice/map は field name や index で host 側へ decode する。したがって当初の「scalar を受け取りやすくする helper」だけなら `RunResult.As` がほぼ答えている。残る問いは、generic な `CallAs[T]` を追加する意味があるか、追加するなら `Result.As` と同じ deep conversion contract を正式に背負うかである。

選択肢:

- `CallAs[T]` は追加せず、`RunResult.As` の contract と examples を育てる
- scalar / simple conversion だけの薄い generic helper に限定し、制限を明記する
- reflection ベースの deep conversion を正式 contract にし、`CallAs[T]` と `Result.As` で共有する

**判断済み: v0.1.0 では `CallAs[T]` を追加せず、既存の `RunResult.As` conversion contract と examples を正式側とする。post-v0.1.0 は利用例を集めてから、追加なし / shallow helper / deep conversion contract を再判断する。** `docs/sketch/ja/improvement-ideas.md` の F5 はこの形で再評価する。

### exit-codes: panic / trap / `os.Exit` の process contract をどうするか？

**解決済み: `minigo run` / shorthand は script panic を exit 2、runtime trap を exit 3、`os.Exit(N)` を exit N で返す。** `os.Exit(0)` は成功であり、その他の run failure は exit 1。usage error は従来通り exit 2 なので、script panic と usage error は status だけでは区別しない。`minigo test` は別 contract のままで、非 PASS（FAIL/PANIC/TRAP）は `go test` に合わせて exit 1。

### package-boundary: v0.1.0 の公開 package/support API の範囲をどこにするか？

**解決済み: `repl` / `syntax` / `resolve` / `pkg/locator` / `pkg/astwalk` / `pkg/gentest` / `pkg/modulewalk` は public support API として残し、`builtin` / `compile` / `minireflect` / `bytecode` / `vm` / `index` は internal 化する。** `runtime` は public support API として残しつつ、stable contract は host exchange、値/container、error/trap、special form、advanced embedding に限定する。runtime implementation は `internal/runtime` に置き、public facade は opaque handle 越しに低級状態を隠す。`VetResult` と `ScriptProfiler` は root `minigo` が所有する public contract に寄せ、`Engine.InternalReplHooks` は unstable implementation seam として stable contract から外す。決定と移行順は [`docs/sketch/ja/plan-public-package-boundary.md`](../sketch/ja/plan-public-package-boundary.md)。

### inspect-query: pure script author は exact signature をどこで引くか？

**解決済み: script module にも minigo dependency を要求する。** `minigo.dev` pseudo import path は即時削除し、非推奨期間は置かない。script から inspect/host/importmanager を使う module は `go.mod` で `github.com/podhmo/minigo` を dependency に持ち、import も `github.com/podhmo/minigo/inspect` などの real module path に揃える。こうすると `go doc` / gopls / vet / REPL inventory query が同じ path を正にできる。dependency を持たない pure script module では engine 実行ができる場合でも、Go tooling による discovery は supported contract にしない。実験記録は `docs/sketch/ja/experiment-agent-discovery.md`、実装 issue は [#1511](https://github.com/podhmo/minigo/issues/1511)。

### minigo.dev: pseudo import path を残すか？

**解決済み: 最終状態として残さない。** 2026-12-08 に podhmo が PR [#1509](https://github.com/podhmo/minigo/pull/1509) review で決定。`minigo.dev/host` / `minigo.dev/inspect` / `minigo.dev/importmanager` の正は real module path に寄せ、removal/migration の実装 scope は [#1511](https://github.com/podhmo/minigo/issues/1511) で管理する。実験記録は `docs/sketch/ja/experiment-agent-discovery.md`。

### newsession-bind: 親で明示 `Bind` した stdlib path は `NewSession` に引き継ぐか？

**解決済み: 引き継ぐ。** 親の explicit `Bind` は session の lazy intrinsic table より優先する。session は lazy install 前の stdlib table を再構築して、table 内 builtin が親エンジンの cache/cwd を捕捉するのを防ぐが、`explicitBinds` に記録された host-supplied table は親から copy する。回帰テストは `TestSelfBoundEngineSessionKeepsExplicitBind`（PR [#1450](https://github.com/podhmo/minigo/pull/1450)）。

### test-command: minigo は test runner を持つべきか？最低限の contract は何か？

**解決済み: 最小 runner を公開する。** `minigo test` は PR [#1447](https://github.com/podhmo/minigo/pull/1447) で入り、session reuse は PR [#1449](https://github.com/podhmo/minigo/pull/1449)、Go 埋め込み API `x/testkit` は PR [#1460](https://github.com/podhmo/minigo/pull/1460) で入った。現行 contract は `minigo help test` が正本で、内部 `*_test.go` の `TestXxx(*testing.T)`、`go test -v` 形の report、`-run`/`-count`/`-timeout`/`--isolate`/`--tagged` などを持つ。外部 `foo_test`、Example、TestMain、Fuzz、`t.Parallel` などは現状 loud に unsupported。設計判断は [`docs/sketch/ja/exploration-minigo-test.md`](../sketch/ja/exploration-minigo-test.md) に残す。
