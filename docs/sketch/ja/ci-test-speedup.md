# CI とテストの高速化 — ボトルネック調査と方針

対象: `podhmo/minigo` の `main`（debe439 時点）
問い: `make test` と GitHub Actions（`.github/workflows/go.yml`）の所要時間はどこで消えているか、どう削れるか。

計測環境: ローカルは 4 コア / 15GB（GitHub ホストランナー ubuntu-latest も 4 vCPU なので比率はほぼ同じ）。

## 1. 現状の CI（main への push、2026-12-02 の 2 回分）

ワークフローは 3 ジョブが並列に走り、全体の壁時計は **約 2 分 30 秒** で `test` と `race-test` が律速。

| ジョブ | ステップ | 時間 |
| --- | --- | --- |
| test | Set up Go（キャッシュ復元含む） | 11–13s |
| test | `make test` | 81–98s |
| test | Strict-lazy conformance（`go test -run 'TestStrictLazy\|TestDeferFacts' . ./compile`） | 3–4s |
| test | `make test-spike`（タグ違いで再ビルド） | 14–16s |
| test | archcheck | 0–1s |
| test | simcheck（`go install gosimilarity` + 実行） | 23–26s |
| race-test | `make test-race` | 93–133s |
| e2e-test | e2e + check-toolchains | 約 25s |

`make test` のログ（PR #1496 の run）では:

```
ok  github.com/podhmo/minigo                 35.084s
ok  github.com/podhmo/minigo/tools/difffuzz  35.120s
（その他は全部 1 秒未満、`(cached)` は 1 つもない）
```

## 2. ボトルネック

### B1. `tools/difffuzz` の `TestGeneratedProgramsCompile`（最大）

4 つのドメイン（num/text/reflect/lang）それぞれで 200 プローブ + その shrink（合計 4000〜9000 プローブ、生成コード 4k〜9k 行）を **1 本の Go プログラムとして `go build`** している。`main` に数千個のクロージャが並ぶので gc のバックエンド（SSA・インライン化）が重い。

- ローカル: text 単体 17s（user 43s）、4 ドメイン並列で 25s / user 85s。`go test ./...` の中では他パッケージと CPU を奪い合って 44s。
- `-race` ジョブでも同じ外部 `go build` をもう一度やっている（race 検出の意味はゼロ）。
- テストの目的は「生成器が出すプログラムが型検査を通る」ことで、最適化コードは不要。
  - `-gcflags='-e -N -l'` で 17s → 7.5s。
  - 関数を 100 プローブずつに分割しても変わらない（17s）。クロージャの総数が支配的。
  - `go vet` の型検査だけなら 1.8s（ただし vet のアナライザが生成コードに反応する危険あり）。
- **キャッシュが効かない**: スクラッチモジュールが `t.TempDir()` に作られ、パスが毎回変わる。`-trimpath` 無しの gc はパッケージディレクトリをアクションIDに含めるので、生成器が同じ出力を出しても毎回フルコンパイルになる。

### B2. CI のビルド/テストキャッシュが実質的に古い

`actions/setup-go` の組み込みキャッシュはキーが `go.sum` のハッシュだけ。`go.sum` が変わらない限りキーは同じで、**最初に保存されたキャッシュが永遠に復元され、更新されない**（184MB）。そのため:

- 毎回ほぼ全パッケージを再コンパイルしている（`make test` 開始からルートの結果が出るまで 50s 以上）。
- テスト結果キャッシュ（`(cached)`）が一度も効かない。`tools/difffuzz` はルートパッケージを import していないので、生成器を触らない PR では本来キャッシュヒットで 0 秒になるはず。

### B3. ルートパッケージの直列実行

ルートパッケージ（`github.com/podhmo/minigo`）のテストはトップレベル 254 本、`t.Parallel()` を使うファイルは 41 中 1 つだけ。テストバイナリを単体で回すと real 15.8s / user 37.7s。CI では B1 と CPU を取り合って 35s。

中でも:

- `session_memory_regression_test.go` の 9 本（`TestCallbackReturned*` / `TestHostHeldStructProjectionRoundTripsAfterGC`）は **全く同じスクリプトを毎回ロード + GC×3 + 9 関数呼び出し** してから 1 つの結果だけを見ている。1 本 1.2–1.6s、合計約 12s（直列時）。
- `TestScriptProfiler`（単体 2s、並列実行下で 12s）: 5ms サンプリングのプロファイラ + `go tool pprof`。時間計測が絡むので並列化には向かない。

### B4. CI の重複・直列ステップ

- Strict-lazy conformance ステップは `make test` に含まれるテストの再実行（3–4s）。
- `make test-spike` はタグ違いでルートを再ビルド（14–16s）。
- simcheck は毎回 `go install gosimilarity@298b2cd` をソースからビルドしている（キャッシュが古いので毎回コンパイル）。
- `test` ジョブ内でこれらが直列に並ぶ。

## 3. 方針（効果の大きい順）

1. **B1**: `TestGeneratedProgramsCompile` のビルドを `-N -l` にし、`-trimpath` + 固定ディレクトリ名で go のビルドキャッシュが効くようにする。`-race` 下ではスキップ。
2. **B2**: setup-go のキャッシュを切り、`actions/cache` を `restore-keys` 付き・キーに `github.sha` を含めて毎回保存する（ジョブごとに別キー）。テスト結果キャッシュが効くようになる。
3. **B3**: 同一結果を再計算しているテストの共有化（session memory regression）。その後、安全なテストから `t.Parallel()`。
4. **B4**: 重複ステップの削除、`test` ジョブの分割（spike / simcheck / lint 系を別ジョブ）で壁時計を max に。

## 4. 進捗ログ

### 4.1 difffuzz の型検査を `go vet` に（B1）

`go build -gcflags=-e` をやめ、`go vet -buildtag` で型検査だけする。`go vet` は go/types で型検査し、gc の型検査器 types2 は go/types と同じソースから生成されているので、検出できる型エラーは実質同じ。`-buildtag` を指定すると走るアナライザがそれ一つに絞られ、生成コードには `//go:build` 行がないので、失敗 = 型エラーになる。

- ローカル: 25s（キャッシュヒットしない）→ **1.3s**（生成器を変えてキャッシュを外しても 1.3s）。
- 途中で試した `-trimpath -gcflags='-e -N -l'` 案は、ミス時 18s・ヒット時 0.7s。ただし `-trimpath` で標準ライブラリも別アクションとして再ビルドになり、コールド時はかえって遅い。vet の方が単純で速い。

### 4.2 CI キャッシュの作り直し（B2）

`setup-go` の `cache: false`、`actions/cache/restore` を prefix 一致（`go-<job>-Linux-`）で復元し、main への push だけがコミットごとのキーで保存する。PR は復元のみ（多数の PR がキャッシュを保存すると 10GB の LRU で main のキャッシュが追い出されるため）。

- 検証中は一時的にこの PR ブランチでも保存していた（計測後に削除済み）。
- キャッシュサイズは test ジョブで約 92MB（旧 184MB）。GOCACHE は 5 日使われないエントリを自分で消すので、増え続けはしない。

### 4.3 `checks` ジョブへの分離（B4）

spike / archcheck / simcheck / budgets を別ジョブにして `test` と並列にした。Strict-lazy ステップは `make test` の部分再実行なので削除。

### 4.4 session memory regression の共有化（B3）

9 本のテストが同じ実行の結果を 1 つずつ読んでいたので `sync.OnceValues` で 1 回にした。単体では一瞬（0.01s）なのに全体では 1 本 1.3s かかっていた原因は **強制 GC×3**: ルートのテストバイナリは後半でライブヒープが 380MB 程度まで育つので、`runtime.GC()` が重い。

- ルートパッケージ単体: real 15.8s → **10.2s**、CPU 37.7s → **19.3s**。

### 4.5 `make -j test`

`make test` をモジュールごとのターゲットに分け（`test-root`、`test-module/<dir>`、`test-storybook-tag`）、CI は `make -j4 --output-sync=target test`。ルートは直列テストが多く、空いたコアで examples を流せる。

- ローカル（ビルドキャッシュ温、テストキャッシュ冷）: 27.1s → **18.7s**。

### 4.6 `TestScriptProfiler` の race 下での遅さ

`recvLoop(300000)`（閉じたチャネルからの受信 30 万回）が race 下で約 5 秒。300ms の時間制限ループ（1000 受信ごとに時計を読む）に変更: race 下 6.7s → **1.8s**。

ついでに見つけたバグ: `"spin loop line"` の検査は `strings.Contains(top, "scriptprof/main.go:10")` で、spin の行（13）ではなく **`Ops` の行（106〜111）に偶然マッチして通っていた**。`Ops` が動いたら失敗したので、`funcLineOf` で spin のループ行を引くように修正し、`profHasFuncAtLine` を末尾一致にした（`:13` が `:130` にマッチしないように）。

### 4.7 mtime の復元（テスト結果キャッシュを CI で効かせる）

go test は「テストが開いたファイルのサイズと mtime」が同じときだけ結果を再利用する。checkout は全ファイルの mtime を現在時刻にするので、testdata を読むパッケージ（ルートを含む）は CI で一度もキャッシュヒットしない。

`.github/scripts/restore-mtime.py` で各ファイルの mtime を最後に変更したコミットの時刻にする（ナノ秒部はコミットハッシュ由来、ディレクトリは子の最大値）。PR の checkout はマージコミットなので `--diff-merges=first-parent` で PR が触ったファイルにはマージコミットの新しい時刻を付け、古いキャッシュに当たらないようにした。ローカルの未コミット変更で誤ヒットしないよう、dirty tree では拒否する。

### 4.8 重いトップレベルテストの `t.Parallel()`

race 下で 0.08s 以上かかるトップレベルテストのうち、安全なもの 33 本に `t.Parallel()` を付けた。並列トップレベルテストは直列テストが全部終わってから一緒に走るので、直列テストとの干渉はない。危険なのは並列テスト同士。

直列のまま残したもの:

- `compile.DeferFacts`（パッケージグローバル）を切り替える `TestDeferFacts` / `TestNetHTTPRoundtripDeferred`。最初はこれも並列にして、他のテストが `mismatched types rune and byte` で落ち、race 検出器が `askIndexed` の読みとテストの書きの競合を報告した。
- プロファイラ系、GC + weak pointer で解放を確かめる系、`TestStdlibIntrinsics`（GOMAXPROCS）、時間依存の並行テスト。
- コーパス（`TestDiffRegressions` / `TestStrictLazyConformance`）。中の直列ケースが `os.Stderr` を差し替えるので、親を並列にすると他の並列テストと衝突する。

結果（ローカル）: 通常 10.2s → **7.8s**、race 32s → **約 24s**。race 下のタイムライン: 0–12s コーパス（並列サブテスト）、12–16s 残りの直列テスト、16–23s 並列トップレベルテスト。

ついでに見つけたもの: `TestScriptProfiler` は `-cpu=1` で毎回落ちる（"quick channel ops"）。main（debe439）でも同じなので既存の問題。TODO.md に記録。

### 4.9 mtime 復元の結果と限界

復元後のキャッシュで回した run では `syntax`・`internal/source`・`pkg/locator`・`x/storybook`・examples の多くが `(cached)` になった。一方ルート・`cmd/minigo`・`repl`・`internal/testrun`・`internal/archcheck`・`x/testkit` は毎回再実行される。`-test.testlogfile` で開いたファイルを見ると、これらは `t.TempDir()` に書いたファイルを開いたり、サブプロセス起動で `/dev/null` を開いたりしていて、どちらも mtime が毎回変わる（作られた直後のファイルは 2 秒ルールでそもそもキャッシュ不可）。テストの書き方を変えない限りキャッシュ対象外。

ディレクトリの mtime は最初「子孫の最大値」にしていたが、それだとリポジトリのルートや PR が触ったファイルの親が毎回変わる。go はディレクトリを読んだテストについて各エントリの名前と stat をハッシュするので、ディレクトリ自体の mtime は固定値（2000-01-01）にした。

### 4.10 コーパス分割（不採用）

コーパスの親テストを並列にして、`os.Stderr` を差し替えるケースだけ別の直列トップレベルテストに分ける案を試した。race 下のタイムラインでは直列フェーズが 16s → 5s に縮んだが、壁時計は変わらず（24–26s）。どちらの形でも 4 コアが埋まっていて CPU 律速になっているため。取り消した。

### 4.11 race ジョブの 2 分割

race のルートは CPU 律速なので、ランナーを増やすしかない。`make test-race-corpus`（コーパス 2 本、race CPU の約 6 割）と `make test-race-rest`（同じテストを `-skip` してそれ以外全部）に分け、matrix で別ランナーに載せた。`make test-race` はそのまま（ローカル用）。

- race のテストステップ: 40s → corpus 12s / rest 22s。

### 4.12 エンジン間で parse/index を共有する `WithAssetCache`（open question 1 の一部）

`Engine.NewSession` で作ったセッション同士は、親の FileSet・パースキャッシュ・インデックスキャッシュ（`sharedAssets`）を元々共有している。この束を `minigo.AssetCache` として公開し、`minigo.WithAssetCache(c)` で独立したエンジン同士でも共有できるようにした。安全性の根拠はセッション共有と同じ（ファイルは内容ハッシュで再検証、インデックスはパース済みファイル集合で引く、パッケージや実行状態は共有しない）。

- まず `NewEngine` で無条件に共有させる一時的な改造で見積もった: 全テスト通過、CPU 17.1s → 12.3s、壁時計 7.8s → 6.3s。
- 正式版ではルートのテストで作るエンジンにだけ共有キャッシュを渡す。除外: 並行ストレステスト（新しいエンジンで初回コンパイルの競合を再現するのが目的）、ベンチマーク、`deferred_facts_test.go`（simcheck が既知の重複として追っている断片の中の行を書き換えることになり、「新しい重複」と判定された）。
- 結果: CPU 17.1s → 約 14s、race 下の壁時計 約 24s → 21s。
- エンジンの中で作られる子エンジン（selfbind など）は共有キャッシュを引き継がない。引き継ぐかどうかは設計判断として残した。
- 「コンパイル済みパッケージ」（チャンク・typedef・`runtime.Package`）までの共有はやっていない。セッション分離と解放の検証（weak pointer）に正面からぶつかるので、別途設計が必要。

ついでに見えたもの: mutex プロファイルでは、待ちの大半が `internal/stdlib/atomic` の組み込みと `runtime.AdoptBuiltinOwner` のプロセス全体ロックだった。並列テストやマルチエンジン利用でのスケーラビリティ課題の候補。

### 4.13 setup-go をやめる

setup-go の 7s の内訳は、ダウンロード 0.7s・展開 1s・**ランナーのツールキャッシュへのコピー 4s**。composite action（`.github/actions/go-env`）で公式 tarball を直接展開し、キャッシュ復元もまとめた。setup + 復元は 10–11s → 4–5s。

最初は `$RUNNER_TEMP/go` に展開したら、テスト結果キャッシュがすべて外れた（GOROOT がテストバイナリに埋め込まれるため）。ビルドのキャッシュは効いていた。setup-go と同じ `$RUNNER_TOOL_CACHE/go/<ver>/x64` に展開するよう直した。

### 4.14 test.work で全モジュールを 1 回の `go test` に（open question 5）

リポジトリ直下に `go.work` を置くと、普段の go コマンドや lint まで workspace モードになる。そこで `make test` だけが `GOWORK=test.work` で有効にする作業ファイルにした。`./...` はワークスペースの入れ子モジュールを含まないので、各モジュールのパターンを明示して渡す。依存バージョンは全モジュールで揃っていて、MVS で上がるものはない。

- `GOWORK` は子プロセスの go にも引き継がれる。difffuzz のスクラッチモジュールが「workspace のメンバーではない」と拒否されたので、そこだけ `GOWORK=off` にした（ユーザーの go.work の下で動かしたときにも必要な修正）。
- 計測（`make -j4 test`、テストキャッシュ冷）: 約 16.7s → 約 15.2s。効果は小さいが、go コマンド 1 本に揃う。

### CI 実測（PR #1497）

| run | 状態 | test | race-test | checks | e2e | 全体 |
| --- | --- | --- | --- | --- | --- | --- |
| ベースライン（main） | 古いキャッシュ | 2m20s | 2m28s | — | 41s | 約 2m30s |
| 89d60c6 | キャッシュ無し（コールド） | 70s | 2m25s | 83s | 43s | 2m25s |
| 117bef5 | 温 | 48s | 55s | 40s | 32s | **約 57s** |
| 64f329e（`make -j4`） | 温、race はルート再実行 | 44s（Test 22s） | 67s | 39s | 40s | 約 69s |
| d0bd42a（mtime 復元の初回） | 温、復元前のキャッシュなのでルート再実行 | 43s（Test 24s） | 69s（ルート race 38s） | 31s | 37s | 約 70s |
| 218a7ed（`t.Parallel`） | 温 | 38s（Test 18s） | 67s（Test 40s） | 37s | 54s（初回コールド） | 約 70s |
| cb59f84（race 2 分割） | 温 | 30s（Test 13s） | corpus 30s / rest 42s（Test 12s / 22s） | 36s | 17s | **約 46s** |

ジョブの固定費（Set up job + checkout + mtime 復元 + setup-go + キャッシュ復元）が 10–14s あり、今はこれが無視できない割合になっている。setup-go は毎回 Go 1.26.0 をダウンロードして展開している。


## 5. Open questions

大胆な前提を置けばできそうな最適化。

1. **コンパイル済み標準ライブラリパッケージをエンジン間で共有する**（parse/index までは 4.12 で実施）。ルートのテストは 1 本ごとに `NewEngine` し、`net/http` や `text/template` などをソースから読み直している（selfbind 系 1 本 0.15–0.2s、HTTP 系 0.3–1s）。前提: コンパイル済みパッケージ（チャンク・typedef）が不変で、エンジンをまたいで安全に共有できる。テストだけでなく実利用の起動時間にも効くはずだが、セッション分離・解放（weak pointer で確かめているテスト群）と衝突する。
2. **race ジョブを軽くする**。race はルート全体を 2 回目のビルドで流していて、PR のクリティカルパス。前提を「race で見たいのは並行実行系のテストだけ」とすれば `-run` で絞れる。あるいは「race は main への push だけ」にすれば PR からは消える。どちらもカバレッジとのトレードオフでメンテナ判断。
3. **コーパスの二重実行**。`TestDiffRegressions` と `TestStrictLazyConformance` は同じ 890 ケースを通常モードと strict lazy で 2 回流す（race 下で各 20s 前後の CPU）。strict lazy がデフォルトになれば片方で済む。
4. **PR でもキャッシュを保存する**。今は main だけが保存する。PR の 2 回目以降の push で PR 固有の差分（そのブランチでしか変えていないパッケージ）もキャッシュヒットにできるが、10GB の LRU で main のキャッシュが追い出されるリスクがある。PR ごとに 1 個だけ残す（キーを PR 番号にして上書き）なら上限が見える。
5. **（4.14 で実施）go.work で全モジュールを 1 回の `go test` に**。examples を `make -j` で並べる代わりに、`go.work` で 1 つの go コマンドに渡せばビルドもテストもスケジューラが一括で並べる。前提: examples が workspace モードで同じように動く（各 go.mod の `replace ../..` と衝突しないか）。
6. **（実施済み）e2e ジョブ**。同じキャッシュの仕組みに乗せた。
7. **プロセス全体ロック**。`internal/stdlib/atomic` と `runtime.AdoptBuiltinOwner` のロック待ちが、並列テストで目立つ（4.12）。
