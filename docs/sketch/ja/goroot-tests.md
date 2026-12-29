# 調査: Go 本体のテストはどれくらい通るか

- status: `accepted`（計測の記録）
- 日付: 2026-12-29（main f70e9648、Go 1.27.5、linux/amd64、4 コア）
- 全部を通すことは目標にしない。通らないものを「対象外」と「直す価値がある」に分けるために測った
- 作業項目の正本は [TODO.md](../../../TODO.md)

## 1. 結論

| 対象 | 一致 / 件数 | 割合 |
|---|---|---|
| 言語のテスト（`$GOROOT/test` の `// run`） | 969 / 1,042 | 93.0% |
| 標準ライブラリの公開パッケージ | 3,711 / 5,758 | 64.4% |
| そのうち、テストが 1 件でも通った 147 パッケージ | 3,711 / 4,404 | 84.3% |
| `internal` を含むパッケージ | 456 / 992 | 46.0% |
| `runtime` 系（`runtime/...`、`syscall`、`weak`、`unique`） | 23 / 721 | 3.2% |

標準ライブラリは、`internal/testenv` と `internal/race` をソースから読ませた値である（§3）。読ませないと公開パッケージは 3,193 件（55.5%）になる。

## 2. 言語のテスト

先頭行が引数のない `// run` で `package main` のファイル 1,055 本を、`tools/difffuzz corpus` で go と比べた。go 自身が単独で実行できない 13 本は除いた。`corpus` は標準出力だけを比べる。go の `println` は標準エラーに、minigo の `println` は標準出力に書くので、不一致になったものは両方を合わせた出力で比べ直した。

初期の計測（[difffuzz-harness.md](./difffuzz-harness.md) §3.3）は直下の 145 本だけで、PASS は 47 本だった。

一致しない 73 本の内訳:

| 本数 | 原因 | 判断 |
|---|---|---|
| 50 | GC、finalizer、`unsafe` でのメモリの読み書き、`runtime` の内部、`reflect.StructOf`、syscall など | 対象外か、`TODO.md` に既出 |
| 11 | 時間切れ（120 秒）。上限を延ばすと `fixedbugs/issue13169.go` は 134 秒、`fixedbugs/issue59680.go` は 53 秒で一致した。`maplinear.go` は計算量の問題（§4） | 速度 |
| 11 | 言語や標準ライブラリの差異 | 直す価値がある（§4） |
| 1 | `fixedbugs/issue13160.go`。同じ変数を並行に読み書きするプログラムで、minigo 自体が `concurrent map iteration and map write` で落ちる | 優先度は低い |

`errorcheck`、`compile`、`rundir`、`runoutput` と、引数付きの `run` は測っていない。

## 3. 標準ライブラリのテスト

テストのある各パッケージで `go test -short` と `minigo test -short` を実行し、トップレベルのテストの結果（成功・skip）が同じかを数えた。Example、Benchmark、Fuzz は含まない。1 件 20 秒で打ち切った。`minigo test` は対象のパッケージ自身をソースから解釈するので、**ホストに束縛した実装（普段のスクリプトが使うもの）の正しさを測ったものではない**。

公開パッケージ 161 個のうち、58 個はそのままで全件一致した。補助パッケージを読ませると 68 個が全件、100 個が 9 割以上一致した。

| 主な例 | 一致 / 件数 |
|---|---|
| `strconv`、`text/template`、`encoding/csv`、`go/ast`、`net/url`、`maps` | 全件 |
| `net/http` | 556 / 632 |
| `math/big` | 192 / 206 |
| `go/types` | 143 / 160 |
| `encoding/json` | 100 / 108 |
| `bytes` | 88 / 95 |
| `strings` | 65 / 70 |

まとまって落ちる原因:

| 件数 | 原因 | 判断 |
|---|---|---|
| 約 1,160 | `net`、`os`、`reflect`、`time`、`testing`、`sync`、`os/exec` など、`runtime` と直結したパッケージをソースから解釈できず、1 件も始まらない | 対象外。minigo はこれらをホストに束縛している |
| 143 | `crypto/x509` の変数の初期化が 100 秒で終わらない | 速度 |
| 約 150 | `testing/synctest` がない（`database/sql` の 107 件など） | 既出（`TODO.md`） |
| 62 | `crypto/tls` が呼ぶ `testing.checkParallel` がない | テスト専用 |
| 約 50 | `html/template` をソースから解釈すると、束縛された構文木と型が合わない | 既出（`TODO.md`） |

`minigo test` が束縛する `internal/testenv` には `SetGODEBUG` しかない。そのため `bytes` の 95 件や `math/big` の 206 件は、始まる前に止まる。`--src internal/testenv,internal/race` を付けると先へ進み、一致は約 520 件増える。

## 4. 直す価値がある差異

小さいスクリプトで再現し、`testdata/difffuzz` に `PENDING` で固定した。

止まらずに違う結果になるもの:

| 再現 | go | minigo |
|---|---|---|
| `min(uint(1<<63), 3)` | `3` | `9223372036854775808` |
| `d := 1e3 * time.Millisecond` | `1s`（`time.Duration`） | `1e+09`（`float64`） |
| `image.Paletted` の `At` の結果 `c` への `c.(color.RGBA)` | 成功 | 失敗。型が `*color.RGBA` になる |
| `slog.NewJSONHandler` に渡した値の `MarshalJSON` が panic する | `"!PANIC: boom"` | `{}` |
| `bits.Div64(1, 0, 0)` の panic の値 | `integer divide by zero` | `panic called with nil argument` |

エラーで止まるもの:

- ジェネリクス: `from[T, *T](...)` のようなポインタ型引数の明示、`type C comparable` の制約、`~struct{ Value T }` を持つ制約、別名 `type U = G[string]` のメソッド式
- `reflect.TypeOf(uintptr(1)).Bits()`、`_` という名前のメソッドを 2 つ持つ型、`select` の `case x := (<-c):`

計算量: map の `range` は、始めるたびに map の大きさに比例した時間がかかる。`for len(m) > 0 { for k := range m { delete(m, k); break } }` は、1 万要素で minigo が 6.3 秒、go が 1.6 ミリ秒だった。

まだ小さくしていないもの: `map.go` の `cannot use nil *T as *T`、`fmt` の `TestSprintf` の `index out of range [1] with length 17`、`go/doc` のテストで minigo 自体がスタックを使い切る件、`crypto/internal/fips140/bigmod` の `TestRightShift`。

## 5. 再現手順

```
go build -o /tmp/minigo ./cmd/minigo
go -C ./tools/difffuzz run ./ corpus -minigo /tmp/minigo -timeout 15s "$(go env GOROOT)/test/typeparam"
cd "$(go env GOROOT)/src/bytes" && /tmp/minigo test -short --src internal/testenv,internal/race .
```
