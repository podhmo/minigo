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

（ここに各施策の before/after を追記していく）

## 5. Open questions

（大胆な前提を置けばできる最適化をここに残す）
