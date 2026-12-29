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

上の 4 件は、この測定の後に直した。同じ場所にあった、`time.Duration` どうしの割り算の結果が `int` になる誤り（`d / time.Millisecond` を `1µs` ではなく `1000` と表示する）も直した。

エラーで止まるもの:

- ジェネリクス: `from[T, *T](...)` のようなポインタ型引数の明示、`type C comparable` の制約、`~struct{ Value T }` を持つ制約、別名 `type U = G[string]` のメソッド式
- `reflect.TypeOf(uintptr(1)).Bits()`、`_` という名前のメソッドを 2 つ持つ型、`select` の `case x := (<-c):`

計算量: map の `range` は、始めるたびに map の大きさに比例した時間がかかる。`for len(m) > 0 { for k := range m { delete(m, k); break } }` は、1 万要素で minigo が 5.0 秒、go が 1.2 ミリ秒だった（§5）。

まだ小さくしていないもの: `map.go` の `cannot use nil *T as *T`、`fmt` の `TestSprintf` の `index out of range [1] with length 17`、`go/doc` のテストで minigo 自体がスタックを使い切る件、`crypto/internal/fips140/bigmod` の `TestRightShift`。

## 5. 遅さはチューニングの要る領域か

判断の基準は 2 つ。**普段のスクリプトが踏む操作か**と、**VM 全体ではなく、その操作だけを直して済むか**。

時間切れは 122 件と、`crypto/x509` の 143 件（全件が同じ初期化を待つ）だった。122 件のうち 54 件は暗号で、残りのうち 60 件を 1 件ずつプロファイルした（上限 45 秒）。ほとんどは、テスト対象のパッケージ自身の計算（ビット演算、多倍長整数、画素や要素ごとのループ）を VM が大量に実行している時間だった。これは [investigation-vm-instruction-cost.md](./investigation-vm-instruction-cost.md) で調べたとおり、VM の小さな改良では 2 割ほどしか縮まない。

時間切れのテストだけでは普段の使い方が分からないので、標準ライブラリの主な処理を約 45 種、普通のスクリプトとして go と比べた。要素数を 2 倍にして時間の伸びを見る確認も、約 30 種の操作で行った。

| 判断 | 対象 | go | minigo | 理由 |
|---|---|---|---|---|
| やる | `sort.SearchInts`（10 万要素で 1 回） | 94 ns | 10 ms | 呼ぶたびにスライス全体を写している。`SearchStrings` と `SearchFloat64s` も同じ。`slices.BinarySearch` は 2 µs で済む |
| やる | map から 1 件ずつ取り出して消すループ（1 万要素） | 1.2 ms | 5.0 秒 | `range` を始めるたびに全部のキーを写している |
| やる | `md5`、`sha1`、`sha512`（1 MB） | 0.7〜2.1 ms | 2.2〜8.1 秒 | ファイルのハッシュは普段使う。束縛済みの `sha256` は 1.4 ms なので、同じ方法で束縛できる |
| やる | `go/format.Source`（10 KB、関数 400 個） | 3.7 ms | 1.7 秒 | コード生成で必ず通る。`examples/minigo-generate` は自分で束縛している。`format.Node` の扱いを決める必要がある |
| 様子見 | `encoding/xml`（1,000 件） | 1.1 ms | 770 ms | 使う例が出てから決める |
| 様子見 | `encoding/gob`（1,000 件の往復） | 0.5 ms | 375 ms | 同上 |
| 様子見 | `compress/zlib` の書き込み（1 MB） | 4.7 ms | 710 ms | 束縛していない `hash/adler32` が主。同上 |
| 様子見 | `image/png` の往復（500×500） | 5.9 ms | 3.5 秒 | 画素ごとに解釈した `image` を呼ぶ。同上 |
| やらない | AES などの暗号、`math/big` の内部、大きなデータのテスト | | | スクリプトで大量に計算する使い方は想定しない |

このうち `sort.SearchInts`、`SearchStrings`、`SearchFloat64s` と、`md5`、`sha1`、`sha512` は直した。10 万要素の `SearchInts` は 2 µs、1 MB のハッシュは `md5` が 1.4 ms、`sha1` が 0.7 ms、`sha512` が 2.1 ms になった。

`strings`、`bytes`、`strconv`、`append`、map の読み書き、`sort.Slice`、`bufio.Scanner` などは、要素数に比例した時間に収まっていて、直す必要のあるものは見つからなかった。

遅さとは別に、深い再帰を使う 5 件（`encoding/asn1` の `TestUnmarshalNestingLimitSlice` など）は、`minigo test` の `-timeout` を過ぎても止まらなかった。原因は調べていない。

## 6. 再現手順

```
go build -o /tmp/minigo ./cmd/minigo
go -C ./tools/difffuzz run ./ corpus -minigo /tmp/minigo -timeout 15s "$(go env GOROOT)/test/typeparam"
cd "$(go env GOROOT)/src/bytes" && /tmp/minigo test -short --src internal/testenv,internal/race .
```
