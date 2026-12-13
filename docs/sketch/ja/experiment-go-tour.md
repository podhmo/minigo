# A Tour of Go 完走実験（issue #1525）

対象: [issue #1525](https://github.com/podhmo/minigo/issues/1525)。公式 tour のコード例を pinned commit から取り出し、成功すべきものは minigo で実行し、意図的な失敗例は回復可能なエラーになることを確認したうえで修正版を実行する。

結論: **完走できた**。106 件の upstream corpus のうち 93 件はそのまま実行成功、11 件は意図どおりの失敗を制御されたエラーで報告、2 件は `norun` の長時間実行例として個別確認した。11 件の exercise については official solutions を写した修正版を一時 workdir に用意し、すべて実行成功と出力検証まで行った。

## 1. corpus と harness

tour のコード本文は `golang/tour` ではなく `golang/website` の `_content/tour` にある。pin は次のとおり。upstream の大量のコード例自体は repo に vendor しない方針になったので、この文書に commit id だけを残す。

- `golang/website`: `560077d51958213ba3e68f647ceaaff2addfb977`
- `golang/tour`: `11c9ad7eadf5e916a1137ad4dcc113f307f27874`
- upstream example: 106 件を一時 workdir に展開して実行した。repo には commit していない
- support package: `golang.org/x/tour/pic` / `reader` / `tree` / `wc`。module version `v0.1.0` のこれらのソースは pinned commit と一致することを確認した

実験時の一時 harness は 106 件を走査し、成功すべき例は `Run` がエラーなしで終わることだけを検証した。時刻・乱数・goroutine 順序を含む例が多いので、stdout exact match は要求しなかった。exercise 修正版は、決定的なものは stdout hash、map 順序と goroutine 順序が絡むものは内容 assertion、PNG 出力は decode 後の画像内容で検証した。upstream corpus と修正版 exercise はコミットしないので、永続化した regression test は小さな `testdata/difffuzz` case 側に寄せる。

## 2. 分類

| 分類 | 件数 | 扱い |
|---|---:|---|
| 実行成功すべき例 | 93 | 一時 harness で成功を確認 |
| 意図的な compile/runtime failure | 11 | minigo が制御されたエラーを返すことを確認 |
| `norun` の長時間実行例 | 2 | harness では skip。個別に挙動確認 |
| exercise 修正版 | 11 | 一時 harness で成功と出力を確認 |

意図的な失敗例の結果:

| file | minigo の報告 |
|---|---|
| `basics/exported-names.go` | `cannot refer to unexported name math.pi` の runtime trap |
| `concurrency/exercise-equivalent-binary-trees.go` | `missing function body` |
| `flowcontrol/exercise-loops-and-functions.go` | `missing return` の runtime trap |
| `methods/exercise-images.go` | `cannot use main.Image as Image` の runtime trap |
| `methods/exercise-reader.go` | `cannot use main.MyReader as io.Reader` の runtime trap |
| `methods/exercise-rot-reader.go` | `not an io.Reader` の runtime trap |
| `methods/interfaces.go` | `cannot use main.Vertex as Abser` の runtime trap |
| `methods/nil-interface-values.go` | nil interface method call の panic |
| `methods/type-assertions.go` | failed type assertion の panic |
| `moretypes/exercise-fibonacci-closure.go` | `missing return` の runtime trap |
| `moretypes/exercise-slices.go` | `missing return` の runtime trap |

`norun` の 2 件:

- `flowcontrol/forever.go`: timeout まで無限ループを継続
- `solutions/http.go`: server が起動し、`/string` は `I'm a frayed knot.`、`/struct` は `Hello: Gophers!` を返した

## 3. exercise の修正版

upstream file は変更せず、official solutions の algorithm を使った修正版を一時 workdir に置いた。対象は次の 11 件。これらも upstream corpus に含まれるコードなので repo には残さない。

- `flowcontrol/exercise-loops-and-functions.go`
- `methods/exercise-errors.go`
- `methods/exercise-images.go`
- `methods/exercise-reader.go`
- `methods/exercise-rot-reader.go`
- `methods/exercise-stringer.go`
- `moretypes/exercise-fibonacci-closure.go`
- `moretypes/exercise-maps.go`
- `moretypes/exercise-slices.go`
- `concurrency/exercise-equivalent-binary-trees.go`
- `concurrency/exercise-web-crawler.go`

`reader.Validate` は `OK!`、`wc.Test` は全件 `PASS`、rot13 は `You cracked the code!`、tree は同一 tree で true / 異なる treeで false、crawler は 5 URL を mark して終了した。画像例は base64 文字列の hash ではなく PNG decode 後の寸法と画素を見る。Go の PNG encoder の圧縮結果は Go version 差で変わり得る一方、画像の意味内容は exercise の意図そのものだからである。

## 4. minigo 側で直したもの

### 4.1 result がある関数の fallthrough

空の `func Sqrt(x float64) float64 {}` のような関数を呼ぶと、以前は host の operand stack underflow として raw panic stack が出ていた。これは script 作者にとって回復可能なエラーではない。

`compile` は関数末尾に到達した result-bearing function に対して `missing return` の `OpTrap` を置く。末尾が明らかに terminating statement の場合は従来どおり `OpReturn` だけを置く。ここでの termination 判定は conservative で、証明できない valid な infinite loop 等には dead trap が残るが実行時には到達しない。invalid な fallthrough だけが `runtime trap: missing return` になる。

### 4.2 named-file program の bodiless declaration

`func Walk()` のような bodiless declaration は、assembly や `//go:linkname` の逃げ道として残している。しかし `go run file.go` 相当の named-file program には assembly file を足せないので、linkname のない bodiless declaration は gc では compile error である。minigo の lazy compile では main から到達しない関数は compile されず、`concurrency/exercise-equivalent-binary-trees.go` が exit 0 に見えていた。

`Run` / `RunFiles` で synthetic `<file>` package を実行するときだけ、body のない declaration を実行前に検査する。`//go:linkname` は gc と同じく例外にする。

### 4.3 review で見つかった boundary の修正

初回の実装レビューでは、tour 完走そのものではなく host/source boundary の partial な再現例が 4 件見つかった。いずれも小さな regression test を残して修正した。

- `image/png` を host bind すると、host 側の `image` registry には png が登録されるが、source 解釈された `image` package の registry には登録されず、`image.Decode` が `image: unknown format` になった。`image/png` の init side effect に相当する登録を、`image.Decode` / `image.DecodeConfig` の初回呼び出し時に script-side registry へ遅延 mirror する。単に `Engine.Package` で load しただけでは `image` を初期化しない境界は保つ。
- `rand.New` は host 側が `rand.Source` interface を要求するため、script 実装の `Int63` / `Seed` を渡せなかった。generic な `scriptIface` をさらに広げるのではなく、`math/rand.Source` / `Source64` 用の narrow proxy を用意し、script が宣言していない method を opportunistic type assertion から見せないようにした。
- `//go:linkname` と bodiless declaration の間に blank line があると、doc comment だけを見る実装では例外扱いできなかった。gc は file 内の linkname directive を declaration に対応付けるので、minigo も file comments から local name を集める。
- script image / color callback 内の panic は `scriptIface.call` の error 戻り値を捨てていたため、host `png.Encode` が成功したように見えた。error は host panic として再送出し、minigo 側では元の script panic / trap として recover できる。

## 5. native bind に寄せた package と source mode の記録

方針は「unsafe / OS / architecture internals に入るものは最小の native bind で迂回し、source mode 化に必要な情報を残す」だった。

| package | native bind にした理由 | source mode の障壁メモ |
|---|---|---|
| `math/rand` | package-level PRNG が runtime/locked source internals に入る | source 解釈では global source が初期化されず nil pointer 系で落ちた。`rand.New(rand.NewSource(...))` は deterministic、`rand.Seed` は modern Go の `randseednop` default で事実上 no-op なので regression test は global output の性質と local source の exact outputを分けた |
| `hash/crc32` | architecture-specific assemblyと `internal/cpu` feature probe を使う | init で `unsafe.Offsetof(cpu.X86.HasAVX512VPCLMULQDQ)` を経て array length / unsafe layout 周辺まで進み、`reflect: Len of non-array type [CacheLinePadSize]uint8` で落ちた。一般化コストが高い |
| `image/color` | encoder へ渡す model singleton の identity が必要 | script proxy の `color.RGBAModel` は host singletonと interface identity が一致せず、`image/png` が 8-bit pathではなく 16-bit pathを選んでいた。host bind により `color.RGBAModel` の identity が保たれる |
| `image/png` | deflate compression pipeline が深く、source 解釈では実用的な時間で終わらない | host `png.Encode` に script `image.Image` / `color.Color` を渡す必要がある。`internal/hostbridge/image.go` が `ColorModel` / `Bounds` / `At` / `RGBA` / `Convert` を proxy する |

`image/color` を host bind したあとは、custom image exercise の PNG が native Go と byte identical になった。ただしテストでは PNG bytes ではなく decode 後の画像内容を見る。encoder の byte stream は Go version 間で変わり得る実装詳細なので、upstream oracle exact matchの対象にしない。

## 6. 迂回・観察メモ

- tour の入口は `golang/tour` repository ではなく `golang/website` の `_content/tour` だった。support packageだけ `golang/tour` にある。
- 初期 sweep で `solutions/http.go` が `address already in use` になったのは、timeout した native `go run` の child process が残って port 4000 を握っていたためだった。残プロセスを止めると minigo でも server は正常に起動した。
- `concurrency/channels.go` と `solutions/webcrawler.go` の stdout 順序は goroutine scheduling 依存で native Go とも安定しない。成功判定に順序を使わない。
- `moretypes/append.go` の capacity は native Go と差が出る。Go spec上は implementation-specific だが、minigo は gc の growslice model を寄せている途中で、non-escape proof までは持っていない。既存の append capacity TODO/residual と同じ系統として扱い、この実験では完走ブロッカーにしなかった。
- `math/rand` の regression で `rand.Seed` に依存する exact output を期待すると modern Go では再現しない。`randseednop` default の影響である。
- PNG の exact hash pin は CI で一度失敗した。原因は minigo の意味差ではなく、host Go の encoder output差なので semantic assertion に変えた。
- race detector 付きでは 256x256 pixel loop の解釈だけで 20 秒を超えた。`pic` は表示用 support package なので host bind も検討したが、host 関数は engine output ではなく process stdout に書くため capture 契約が変わる。一時 harness では example 側の source 解釈を保ち、per-file timeout を 60 秒にした。

## 7. 残っている論点

今回の完走条件には入れなかったが、issue 本文にある「完走後に考えること」に対応する論点は残る。

- network / os 機能を制限した custom interpreter を簡単に作る方向は未実装。今回は `solutions/http.go` も host networkを使って動かした。
- `math/rand` / `hash/crc32` / `image/png` の source mode parityは未対応。必要な障壁は §5 に記録したが、unsafe layout、assembly、internal/cpu、deflate pipelineを source解釈で支えるかどうかは個別の設計判断になる。
- append capacity の gc exactness は escape analysisがない限り完全には合わない。Go spec互換という意味では不要だが、minigo が既に gc model を寄せている以上、さらに寄せるかどうかは別途判断する。

これらは今回の完走をブロックしないため open questions には追加しなかった。判断が必要になった時点で個別 issue / TODO に分ける方がよい。

## 8. 検証

実験時は一時 harness で `go test . -run '^TestTour(Corpus|FixedExercises)$' -count=1` を通した。upstream/fixed corpus を外した後の永続 regression では少なくとも次を確認する。

- `go test . -run 'TestDiffRegressions/(missing_return|png_custom_image|png_decode_registered|png_callback_panic|mathrand_seed_perm|mathrand_script_source|crc32_ieee|color_palette)$' -count=1`
- `make format`
- `make lint`
- `make archcheck`
- `make test`

このほか `solutions/http.go` については起動後に `curl` で `/string` と `/struct` を確認した。
