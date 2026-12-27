# Open questions（未決事項）

作業セッションだけでは決められなかった判断を置く場所。1 項目 1 問とし、何がブロックされているか、選択肢、誰が決めるかを書く。判断が付いた項目と明示的に延期が決まった項目は open な問いとして残さず、参照用の「判断済み」に畳む。

## 判断済み（参照用）

### stderr-stream: engine-controlled stderr API は今必要か？

v0.1.0 では script-visible `os.Stderr` は real `*os.File` で、direct write と `fmt.Fprint(os.Stderr, ...)` は host process stderr に出る。一方、`Engine.BoundOf("os").Globals.Set("Stderr", facade)` で差し替える workaround はあり、zuru の検証では direct write、`fmt.Fprint`、さらに `cmd.Stderr = os.Stderr` とした child process output まで capture できた。facade は `*os.File` embed、`Write` / `WriteString` / `ReadFrom` override、`APIType` / `UnwrapHost` という小さい形で、少なくとも basic write surface では動く。builtin `print` / `println` がこの facade を通らない問題は独立した bug として issue [#1566](https://github.com/podhmo/minigo/issues/1566) で追う。

**判断済み: 現時点では engine-controlled stderr API は追加しない。** zuru が必要とする basic surface は embedder-side facade で成立しており、facade が real `*os.File` でないことによる実害はまだ観測されていない。stdout/stderr の対称性と facade 複製を避けられる点は upstream の design benefit だが、現時点では blocker ではない。実害、複数 embedder での重複、または #1566 の contract を stdout/stderr 分離へ redesign する判断が出た時点で、`WithError` や engine-owned stderr facade を再検討する。証拠: [zuru の output interception surface 検証](https://github.com/podhmo/zuru/blob/89ce5720f233fa94e85026646eb3076bd78b7360/docs/sketch/ja/2026-12-19-output-interception-surface.md)、issue [#1567](https://github.com/podhmo/minigo/issues/1567)。

### output-attribution: output byte stream に execution identity を載せる API は今必要か？

execution identity 自体は既に一部 public である。`runtime.VMCaller.Task()` は script goroutineの `runtime.Task` を返し、zuru は host intrinsic の中で dependency task へ attribution できている。欠けているのは identity の存在ではなく、それを output path に通すことである。`WithOutput` は `io.Writer` だけを受け取り、`fmt.Println` や direct `os.Stdout` write がその writer に届く時点では caller/task が分からない。特に direct `os.Stdout` write は host object の method 内で発生するため、`fmt` binding だけを caller-aware にしても解決しない。

embedder-side の完全な workaround はない。構造化 output が必要な箇所では `task.Log` のような `VMCaller` を受け取る host intrinsic を使うか、attribution を諦めるかになる。process-global writer や goroutine 推測では parallel execution に耐えない。

**判断済み: 最小 API shape は `WithOutput` writer の optional interface `TaskOutputWriter` とする。** writer factory / output event hook / task-local output binding に対して、既存の byte sink contract を保ったまま additive に導入でき、caller を知る output path だけが `WriteTask` を使う。nil task は root script goroutine、host internal code など caller context を失う path は従来通り `Write` に落ちる。したがって complete coverage ではないが、`fmt.Print*`、builtin `print` / `println`、direct `os.Stdout` write という embedder-side workaround のない主要 surface を parallel execution で correlation できる。証拠: issue [#1568](https://github.com/podhmo/minigo/issues/1568)、[zuru の output interception surface 検証](https://github.com/podhmo/zuru/blob/89ce5720f233fa94e85026646eb3076bd78b7360/docs/sketch/ja/2026-12-19-output-interception-surface.md)。

### load-init-tracing: logical package load/init tracing hook は今必要か？

現行 public API でも初期の logical load trace はかなり構成できる。`Engine.WithResolver` の wrapper は実際に source load された package を `Locate` / `LocateDir` / `LocateFiles` として観測でき、`Engine.BoundPackages` は host-bound import の exact classification に使える。user-written dependency は static import scan と join する。zuru はこの組み合わせで user source、host-bound、host-internal source load、ambiguous origin を分類する prototype を通した。

残る gap は、cache 済み package の trigger 分類、lazy load を起こした task attribution、package init start/end event である。`ImportRef.Load` は `context.Background()` で loader を呼ぶため、resolver wrapper から trigger task は復元できない。`WithInitMode` は initialization semantics の option であり、tracing hook ではない。

**判断済み: 現時点では upstream hook を追加しない。** zuru の初期 run-level `load.package` はこれらの gap を保証しないことで成立し、lazy/init attribution は debugging 精度の改善候補であって foundation の blocker ではない。unexplained load cost、init failure、init 中の副作用が concrete operational pain になった時点で、raw resolver event ではなく logical lifecycle event として API を設計する。証拠: issue [#1569](https://github.com/podhmo/minigo/issues/1569)、[zuru の load classification 検証](https://github.com/podhmo/zuru/blob/89ce5720f233fa94e85026646eb3076bd78b7360/docs/sketch/ja/2026-12-19-load-classification.md)、[minigo InitMode の検証](https://github.com/podhmo/zuru/blob/89ce5720f233fa94e85026646eb3076bd78b7360/docs/sketch/ja/2026-12-19-init-mode.md)。

### fs-effect-hook: filesystem effect interception hook は今必要か？

filesystem mutation の selected observation は embedder-side で可能である。`Engine.BoundSymbols("os")` は v0.1.0 で 92 symbols を返し、zuru の検証では high-value filesystem mutator 14 個 (`Chmod`, `Create`, `CreateTemp`, `Link`, `Mkdir`, `MkdirAll`, `MkdirTemp`, `OpenFile`, `Remove`, `RemoveAll`, `Rename`, `Symlink`, `Truncate`, `WriteFile`) と environment/process-state mutator 4 個 (`Chdir`, `Clearenv`, `Setenv`, `Unsetenv`) を enumerate できた。`BoundOf("os").Globals.Set` で `os.WriteFile` を差し替えると、source-interpreted helper package 経由の call でも observe でき、実 mutation と event 記録を両立できた。

ただしこれは complete coverage ではない。patch していない package-level API、`OpenFile` / `Create` が返す file handle の mutating method、host-internal code、subprocess 内部の mutation は残る。特に `os.OpenFile` + returned handle `WriteString` は file を作りながら event に出ないことが確認済みである。

**判断済み: 現行 selected coverage を implementation blocker にはしないが、returned-handle coverage は hypothetical completeness ではなく concrete design tradeoff として残す。** trusted dry-run を agent が review する用途では、`os.Create` / `os.OpenFile` + returned handle write という普通の pattern を説明できないことは実害である。ただし complete coverage は file object facade、source-interpreted package、host-internal operation、subprocess 内部まで広がる大きい upstream scope なので、即時 requirement にはしない。zuru は interim として high-value package-level mutator の explicit coverage と coverage 外の明示を続け、issue では central effect hook、file object facade、embedder-side enumeration のどれが正しい境界かを security sandbox とは別の observability/policy boundary として比較する。証拠: issue [#1570](https://github.com/podhmo/minigo/issues/1570)、[zuru の file effect coverage 検証](https://github.com/podhmo/zuru/blob/89ce5720f233fa94e85026646eb3076bd78b7360/docs/sketch/ja/2026-12-19-file-effect-coverage.md)。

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

**解決済み: `GoValue` boxing ではなく、`*runtime.Slice` が compact `[]byte` backing を持つ first-class 表現を採用した。** backing は write-through で共有し、sub-slice、append within capacity、array pointer conversion、host slice projection の aliasing を保つ。2026-12-21 の再計測では、約 1.11MB × 20 回の `os.ReadFile` + `string(b)` が 243–278ms / 404MB から 14–18ms / 43MB へ下がった。調査経緯と残る interpreter loop コストは [`../sketch/ja/investigation-readfile-memory.md`](../sketch/ja/investigation-readfile-memory.md) を見る。

PR [#1438](https://github.com/podhmo/minigo/pull/1438) は compact 案を段階導入する方向を推している。まず read-only compact byte slice を用意し、write 時に materialize し、その後に append / copy / write を native 化する段階案。ただしこれは推奨であって決定ではない。`.Elems` 直接参照は test を除く `.go` ファイルで約 363 箇所あるため、アクセサへの機械的置換コストもトレードオフに含める。

### check-command: deep trap 列挙は `minigo check` にするか `vet --deep` にするか？

`minigo vet` は既に未登録 stub call と performance hint を出すが、関数本体を eager compile まではしない。deep checker なら、対象 package だけを strict lazy compilation で compile し、埋め込まれた `OpTrap` の位置を `file:line:col` として列挙できる。`WithStrictLazyCompile` は既にあるので、欠けているのはコンパイル能力ではなく公開コマンド形と報告 contract。import 先までは eager load しない。価値自体はあると考えているが、コマンド形と public contract が未決定。

選択肢:

- 独立した `minigo check` コマンドを追加し、`--json` も出す
- 静的解析の入口を 1 つに保ち、`minigo vet --deep` にする
- gopls/editor に任せ、vet は minigo 固有の host boundary の間違いに絞る

**判断済み: v0.1.0 には含めない。post-v0.1.0 は「どの問題を解くのか」の整理と prototype 調査が先で、最終形は `minigo vet --deep` 寄りだが確定ではない。** `docs/sketch/ja/improvement-ideas.md` の F1 はこの問題整理から再評価する。

**追記（2026-12-26）:** `OpTrap` の列挙を試作したところ、未定義の名前を見逃し、正しい関数の `missing return` を誤って報告した。名前を index と束縛表に直接照合する方式を推す。根拠は [roadmap-post-v0.1.0.md](../sketch/ja/roadmap-post-v0.1.0.md) §6。

**解決済み（2026-12-26）: 名前の照合は `minigo vet` の既定の検査にする。** 対象パッケージの構文木と、直接 import するパッケージの index だけで答えが出る。関数を compile せず、1 パッケージあたり数十 ms で終わるので、`--deep` で分ける理由がない。報告する名前はどれも実行すれば必ず止まるため、stub call と同じく exit 1 とする。フィールド、メソッド、型は検査しない。それらは `go vet` か gopls で分かる。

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

**解決済み: 最小 runner を公開する。** `minigo test` は PR [#1447](https://github.com/podhmo/minigo/pull/1447) で入り、session reuse は PR [#1449](https://github.com/podhmo/minigo/pull/1449)、Go 埋め込み API `x/testkit` は PR [#1460](https://github.com/podhmo/minigo/pull/1460) で入った。現行 contract は `minigo help test` が正本で、`*_test.go`（外部 `foo_test` を含む）の `TestXxx(*testing.T)`、`go test -v` 形の report、`-run`/`-count`/`-timeout`/`--isolate`/`--tagged` などを持つ。`TestMain` も動く。Example、Fuzz、`testing/synctest`、`t.Parallel` などは現状 loud に unsupported。設計判断は [`docs/sketch/ja/exploration-minigo-test.md`](../sketch/ja/exploration-minigo-test.md) に残す。
