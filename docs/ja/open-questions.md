# Open questions（未決事項）

作業セッションだけでは決められなかった判断を置く場所。1 項目 1 問とし、何がブロックされているか、選択肢、誰が決めるかを書く。判断が付いた項目は open な問いとして残さず、参照用の「解決済み」に畳む。

## src-netip: bound-mode-only の stdlib package は `--src` で動かせるか？

`net/netip` を `ModeSource` で読むと package init が unsafe 依存の interning 経路に入り、member call は `cannot use interface value as EmptyInterface` 系の trap になる。中心にあるのは `unique.Make` ベースの interning で、その実装は compiler intrinsic の `abi.TypeFor` と `unsafe.Pointer` による reinterpretation に依存する。

これらは bind も source interpretation もできない。intrinsic には実行できる本体がなく、unsafe aliasing は interpreter の value model に載らない。bound `netip` は動くので、問題は source mode の parity だけである。

選択肢:

- interpreter 側に `unique.Make` / `abi.TypeFor` 用の intrinsic を用意する（asmimpl に似た、package ごとの escape hatch。ただし generics 用）
- `net/netip` は policy として bound-only と宣言し、`--src` は非対応と明記する（bound path は既に動く）
- source mode に一般的な `unsafe.Pointer` モデルを入れる。ただし pointer reinterpret cast の interpreter model が必要になり、かなり大きい

判断: podhmo に確認が必要。`--src net/netip` は source init で再現する。bound `netip` は引き続き parity path。

## readfile-mem: どの slice model で os.ReadFile のメモリ差を埋めるか？

script の `[]byte` は 1 要素ごとに 16 バイトの `runtime.Value` を持つため、32 MB の `os.ReadFile` は RSS が約 560 MB まで膨らむ（issue #950）。再計測でも、20×1MB の `os.ReadFile` + `string(b)` 合計が minigo で約 170ms、`go run` で約 6ms だった（TODO.md の記録）。候補は 2 つあり、どちらにも実コストがある。

- host の `[]byte` を backing にした compact `[]byte`。script が書き込んだときだけ要素 cell を materialize する。index / len / cap / append / copy / range / spread に対応するため、多数の `.Elems` 参照箇所に lazy element ops が必要
- 結果を `*runtime.GoValue` に box し、`string(b)` に fast path を入れる。ただし boxing だけでは `b...`、`copy`、`[]byte(b)`、`slices.*` が壊れ、個別の special case が増え続ける

判断: podhmo に確認が必要。局所的な修正ではなく memory model のトレードオフ。

PR [#1438](https://github.com/podhmo/minigo/pull/1438) は compact 案を段階導入する方向を推している。まず read-only compact byte slice を用意し、write 時に materialize し、その後に append / copy / write を native 化する段階案。ただしこれは推奨であって決定ではない。`.Elems` 直接参照は test を除く `.go` ファイルで約 363 箇所あるため、アクセサへの機械的置換コストもトレードオフに含める。

## exit-codes: panic / trap / `os.Exit` の process contract をどうするか？

`cmd/minigo` は現在、script panic、runtime trap、`os.Exit(N)` のどれでも exit 1。`os.Exit(3)` はメッセージに `exit status 3` を残すが、CLI の exit code として N は伝わらない。compiled Go binary は未回収 panic で exit 2、`os.Exit(N)` なら N になる。一方 `go run` は child status を表示して自分自身は exit 1 になるため、difffuzz は exit code 比較に compiled oracle binary を使っている。CLI の usage error は既に exit 2。

`minigo test` 側は別に決定済みで、非 PASS（FAIL/PANIC/TRAP）なら `go test` に合わせて exit 1。ここで決めるべきなのは `run` / shorthand 実行の contract である。

選択肢:

- すべての run failure を exit 1 のままにする（現状維持）
- script panic だけ compiled Go binary に合わせて exit 2 にする
- panic は exit 2、minigo runtime trap は exit 3 に分け、CI で script のバグと interpreter の未対応面を区別できるようにする
- 上記に加えて `os.Exit(N)` の N を CLI exit code として返し、compiled Go に近づける

判断: podhmo に確認が必要。`docs/sketch/ja/improvement-ideas.md` の U4 がこの判断待ち。

## check-command: deep trap 列挙は `minigo check` にするか `vet --deep` にするか？

`minigo vet` は既に未登録 stub call と performance hint を出すが、関数本体を eager compile まではしない。deep checker なら、対象 package だけを strict lazy compilation で compile し、埋め込まれた `OpTrap` の位置を `file:line:col` として列挙できる。`WithStrictLazyCompile` は既にあるので、欠けているのはコンパイル能力ではなく公開コマンド形と報告 contract。import 先までは eager load しない。価値自体はあると考えているが、コマンド形と public contract が未決定。

選択肢:

- 独立した `minigo check` コマンドを追加し、`--json` も出す
- 静的解析の入口を 1 つに保ち、`minigo vet --deep` にする
- gopls/editor に任せ、vet は minigo 固有の host boundary の間違いに絞る

判断: podhmo に確認が必要。`docs/sketch/ja/improvement-ideas.md` の F1 が小さな CLI 追加になるか、新しい public command になるかが変わる。

## perf-gate: どの性能契約を CI で強制するか？

repository には benchmark があるが、継続的な performance gate はない。PR #1438 の案は、小さな代表 benchmark suite を `benchstat` で比較し、起動時間だけは product pitch の中心なので hard gate にするもの。ただし CI コストと noise 許容値は未決定。

選択肢:

- 起動時間だけを gate し、他の benchmark は informational にする
- 小さな benchmark set を CI で実行し、閾値を超えた悪化を PR にコメントするが fail はしない
- CI performance check は入れず、個別 optimization PR に測定を添える運用を続ける

判断: podhmo に確認が必要。`docs/sketch/ja/improvement-ideas.md` の P5 がこの判断待ち。

## typed-call-api: `RunResult.As` のある今、`CallAs[T]` は必要か？必要なら変換 contract をどうするか？

`Engine.Call` は `runtime.Unwrap(r)` を返す。さらに `RunResult` / `Result.As` は既に public API としてあり、scalar は reflect assign、script struct/slice/map は field name や index で host 側へ decode する。したがって当初の「scalar を受け取りやすくする helper」だけなら `RunResult.As` がほぼ答えている。残る問いは、generic な `CallAs[T]` を追加する意味があるか、追加するなら `Result.As` と同じ deep conversion contract を正式に背負うかである。

選択肢:

- `CallAs[T]` は追加せず、`RunResult.As` の contract と examples を育てる
- scalar / simple conversion だけの薄い generic helper に限定し、制限を明記する
- reflection ベースの deep conversion を正式 contract にし、`CallAs[T]` と `Result.As` で共有する

判断: podhmo に確認が必要。`docs/sketch/ja/improvement-ideas.md` の F5 はこの形で再評価する。

## minigo.dev: pseudo import path を残すか？

script-facing intrinsic は現在、canonical とされる `minigo.dev/host` / `minigo.dev/inspect` / `minigo.dev/importmanager` と、real module path（例: `github.com/podhmo/minigo/host`、`github.com/podhmo/minigo/inspect`）の両方に bind されている。engine 実行だけなら real module path でも同じ intrinsic が動く一方、`minigo.dev` は実在する Go module ではないため、go doc / gopls / vet の query 経路とは一致しない。script を valid Go として扱う設計（I3）に寄せるなら、real module path だけを正にして pseudo path を廃止/非推奨にするほうが一貫する可能性がある。

選択肢:

- `minigo.dev` alias を残し、短い canonical import として both paths を維持する
- 新規 docs/examples/skill は real module path に寄せ、`minigo.dev` は compatibility alias として残す
- migration 期間を決めて `minigo.dev` alias を削除し、script module も minigo dependency を持つ運用にする
- package ごとに判断する（`host` / `inspect` / `importmanager` で public surface の重さが違う）

判断: podhmo に確認が必要。2026-12-08 の実験では `minigo.dev/inspect` を import した script と `github.com/podhmo/minigo/inspect` に変えた script の両方が engine 上で実行できた。cold-agent アームでは real module path を使う方向で discovery を確認中。関連: #1511、#1503、`docs/sketch/ja/experiment-agent-discovery.md`。

## inspect-query: pure script author は exact signature をどこで引くか？

`minigo.dev/inspect` は pure script module から実行できる。script module が host 側 Go module として `github.com/podhmo/minigo` を dependency に持たなくても、`inspect.PackageOf` / `inspect.Decls` は動く。一方で discovery の正にしている `go doc github.com/podhmo/minigo/inspect` は、その module に minigo dependency がないと失敗する。REPL の `:ls minigo.dev/inspect` と `:comp inspect.` は名前と種類を列挙できるが、signature/doc までは出ず、`:doc minigo.dev/inspect` は Go toolchain の package documentation を探しに行って失敗する。

選択肢:

- REPL `:doc` を拡張し、bound package / script-facing intrinsic の signature を minigo 側 metadata から出す
- `minigo help inspect` 相当を追加し、最小限の entrypoint と query 方法だけを埋め込む
- exact signature は host app author 向けと割り切り、pure script author は `:ls` / `:comp` / examples を使う制約にする
- `go doc` を使いたい場合は script module にも minigo dependency を入れる運用にする

判断: podhmo に確認が必要。#1503 では inventory を docs に転写せず query mechanism を正にする方針だったが、pure script author に取っては現状の query mechanism が不完全。2026-12-08 の cold-agent アームでは、minigo dependency を持つ downstream module なら `github.com/podhmo/minigo/inspect` import と `go doc` の両方が成立した。したがって dependency を要求する方向ならこの問いは #1511 に吸収できる。dependency を持たない pure script author を supported user とするなら、REPL `:doc` など別の query mechanism が必要。実験記録は `docs/sketch/ja/experiment-agent-discovery.md`。

## 解決済み（参照用）

### newsession-bind: 親で明示 `Bind` した stdlib path は `NewSession` に引き継ぐか？

**解決済み: 引き継ぐ。** 親の explicit `Bind` は session の lazy intrinsic table より優先する。session は lazy install 前の stdlib table を再構築して、table 内 builtin が親エンジンの cache/cwd を捕捉するのを防ぐが、`explicitBinds` に記録された host-supplied table は親から copy する。回帰テストは `TestSelfBoundEngineSessionKeepsExplicitBind`（PR [#1450](https://github.com/podhmo/minigo/pull/1450)）。

### test-command: minigo は test runner を持つべきか？最低限の contract は何か？

**解決済み: 最小 runner を公開する。** `minigo test` は PR [#1447](https://github.com/podhmo/minigo/pull/1447) で入り、session reuse は PR [#1449](https://github.com/podhmo/minigo/pull/1449)、Go 埋め込み API `x/testkit` は PR [#1460](https://github.com/podhmo/minigo/pull/1460) で入った。現行 contract は `minigo help test` が正本で、内部 `*_test.go` の `TestXxx(*testing.T)`、`go test -v` 形の report、`-run`/`-count`/`-timeout`/`--isolate`/`--tagged` などを持つ。外部 `foo_test`、Example、TestMain、Fuzz、`t.Parallel` などは現状 loud に unsupported。設計判断は [`docs/sketch/ja/exploration-minigo-test.md`](../sketch/ja/exploration-minigo-test.md) に残す。
