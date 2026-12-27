# ロードマップ: よく使われるライブラリをそのまま動かす

- status: `accepted`（2026-12-27）
- 日付: 2026-12-27（main c0a6c892、Go 1.27.5、4 コアで計測）
- 作業項目の正本は [TODO.md](../../../TODO.md)。ここには順序と、その理由だけを書く
- 前のロードマップ: [roadmap-post-v0.1.0.md](./roadmap-post-v0.1.0.md)

## 1. 方針

次の柱は「**よく使われるライブラリを import したコードが、そのまま正しく動く**」にする。中心は `reflect` の差異と、束縛されていないメンバの補充である。

夜間計測の 7 ライブラリは 522 件中 514 件（98.5%）が `go test` と一致していて、新しい差異がほとんど出なくなった。一方、計測に入っていない 14 ライブラリを初めて動かすと、一致は 1,836 件中 1,295 件（70.5%）だった。

## 2. 計測に入っていないライブラリの結果

`libtests` をそのまま使い、対象だけを差し替えた。件数はトップレベルのテストで、`minigo test` が対象にしない Example と Fuzz は除いた。

| ライブラリ | 一致 / 件数 | 試作後 | 主な原因 |
|---|---|---|---|
| goquery v1.14.0 | 345 / 345 | | |
| go-version v1.9.0 | 30 / 30 | | |
| cobra v1.10.2 | 266 / 273 | 266 | 依存の import を解決できない（5 件）、テンプレートの差異（2 件） |
| httprouter v1.3.0 | 29 / 30 | | 型の異なる整数の比較 |
| gorilla/mux v1.8.1 | 61 / 66 | 61 | 関数型に付けたメソッドが見つからない |
| cast v1.11.0 | 25 / 28 | | 未調査 |
| go-yaml (goccy) v1.19.2 | 93 / 123 | 113 | `reflect` の `ConvertibleTo` |
| kong v1.17.0 | 224 / 313 | 237 | `runtime.FuncForPC`、`t.Setenv`、`reflect` |
| mapstructure v2.6.0 | 129 / 190 | 130 | `type H any` の動的な型、`reflect.Value.Convert` |
| goldmark v1.8.8 | 30 / 47 | | `[][]byte` の変換、時間切れ |
| go-cmp v0.7.0 | 3 / 10 | 3 | `reflect.NewAt`、`runtime.FuncForPC` |
| chi v5.5.0 | 35 / 136 | 112 | `os.ModeDevice`、時間切れ |
| gjson v1.22.2 | 25 / 110 | | `unsafe` で文字列の header を読む |
| logrus v1.10.2 | 0 / 135 | | `syscall.Signal`、その先に `x/sys/unix` の本体のない関数 |
| 合計 | 1,295 / 1,836 | 1,406 | |

- 空欄は、試作後に測り直していないもの。合計では元の値を使った。
- 1 パッケージ 60 秒で打ち切り、複数を同時に動かした。chi の 21 件と goldmark の 11 件は、前のテストが時間切れになり、実行されなかった。
- lo と testify も試したが、手元の環境で `go test` が通らず、比較できなかった。

同じ系統のライブラリを使う小さいスクリプトも 13 本動かした。9 本は `go build` した結果と一致した。違ったのは gjson、logrus、mapstructure の DecodeHook、goccy/go-yaml の `any` への Unmarshal の 4 本だった。`minigo test` だけでなく `minigo run` にも影響する。

## 3. 止まらずに違う答えを返す差異

エラーで止まらないので気付きにくい。最優先で直す。

| 再現 | Go | minigo |
|---|---|---|
| `type H any; var h H = 3; fmt.Printf("%T", h)` | `int` | `main.H` |
| `reflect.TypeOf("s").ConvertibleTo(anyType)`（`anyType` は `any` の型） | `true` | `false` |
| `reflect.ValueOf(f).Convert(T)` の後の `x.(T)`（`T` は名前付きの関数型） | 成功 | 失敗。型は `func(...)` のまま |
| 別々の関数 `a`、`b` の `reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()` | `false` | `true` |

## 4. 小さい修正の効果

使い捨ての複製で次を足し、効果を先に確かめた。

- `ConvertibleTo` で interface への変換を認める
- `type H any` に代入した値の動的な型を保つ
- `OverflowInt` で `int64` を扱う
- `os.ModeDevice` などの未束縛の定数と `syscall.Signal`
- `t.Setenv`

一致は 1,295 件から 1,406 件に増えた。

## 5. 進め方

1. §3 の 4 件を直し、`testdata/difffuzz` に固定する（済み）。mapstructure の一致は 129 件から 176 件、go-yaml は 93 件から 118 件に増えた。調べる途中で、`map[H]V`（`type H any`）が `H(1)` と `H(N(1))` を同じキーとして扱う誤りも見つかり、あわせて直した。
2. §2 のライブラリを夜間計測に加える。
3. 束縛の不足（`runtime.FuncForPC`、`t.Setenv`、`os.ModeDevice`、`net.IPv6len`、`bytes.TrimFunc` など）を埋める（済み）。
4. 残りの `reflect` の差異を、止めているテストが多い順に直す。3 とあわせて、14 ライブラリの一致は 1,553 / 1,826（85.0%）になった（夜間計測で飛ばす、時間のかかるテスト 10 件を除いた件数。gjson と logrus は最初の値のまま）。kong は 289 / 313、chi は 133 / 135、go-yaml は 122 / 122。調べる途中で、`m[&s.f]` のようにフィールドや要素へのポインタをキーにした map が値を見つけられない誤りも見つかり、直した。
5. `unsafe` と `x/sys/unix` は、よく使う形だけを扱う（済み）。
   - `reflect.NewAt`、フィールドや要素に届くポインタの加算、`*(*T)(unsafe.Pointer(&x))` のようにその場で読む読み替え（文字列、バイト列、それらの header、数値）を扱う。読み替えたポインタを残す使い方は、元の変数の変更を追えないのでエラーにする。
   - host の値の非公開フィールドは、`reflect.NewAt` を使っても読み書きできない。インタプリタ自身の状態に届くため。
   - `x/sys/unix` のシステムコールはすべてエラーにする。例外は、端末かどうかを調べる `TCGETS` だけ。それまでは、本体のない関数が何もせずに成功を返していた。
   - 14 ライブラリの一致は 1,780 / 1,822（97.7%）になった（時間のかかるテスト 14 件を除いた件数）。gjson は 105 / 106、logrus は 123 / 135、kong は 312 / 313、go-cmp は 7 / 10。
   - logrus は `x/sys/unix` の初期化に 4.6 秒かかっていた。変数の初期化順を決める処理が変数の数の 2 乗の時間を使っていたためで、直して 0.1 秒になった。
6. 終わりの条件を測るために、別の 10 ライブラリを動かした。最初の実行での一致は約 33% で、条件を満たさなかった。見つかった原因を直した（済み。§7）。
7. `minigo inspect` と合わせて v0.3.0 を出す。
8. さらに別の 10 ライブラリで、終わりの条件を測り直す。

**終わりの条件:** まだ試していない別のライブラリを 10 個選び、最初の実行で 90% 以上が一致する。直したライブラリの一致率で測ると、7 ライブラリと同じように頭打ちになるため。90% は仮の値。

## 6. 今は進めないもの

| 候補 | 判断 | 根拠 |
|---|---|---|
| 並行実行の段階2と3 | 見送る | 1 つの Session を並行に呼ぶ予定が、今のところ見当たらない |
| `minigo test` の反復をさらに速くする | 見送る | 下の表のとおり、速さは足りている |
| go-classic-mpa-sample の `internal/web` | 後回し | argon2 をホストで動かす指定が要る。`--empty` だけでは 154 件中 1 件しか一致しなかった。恩恵がこのアプリに偏る |
| `minigo inspect` の拡張 | 使ってから決める | 入ったばかりで、まだリリースしていない |
| VM の高速化 | 見送る | 今回の不一致の主因ではない。時間切れは chi と goldmark の一部だけ |
| #1567、#1569、#1570 の hook | 見送る | 延期の条件が変わっていない |

| 対象 | go（ビルドキャッシュなし） | go（あり） | minigo |
|---|---|---|---|
| `internal/export` のテスト | 22.7 秒 | 0.38〜0.79 秒（編集後） | 0.04〜0.06 秒 |
| yaml.v3 を使うスクリプト | 4.5 秒 | 0.17 秒 | 0.08 秒 |
| cobra を使うスクリプト | 6.1 秒 | 0.22 秒 | 0.05 秒 |

minigo の利点が大きいのは、キャッシュのない最初の実行である。そこで import したライブラリが動かなければ、利点は使えない。

## 7. 別の 10 ライブラリの結果

終わりの条件を測るために選んだ 10 ライブラリの、修正後の結果。最初の実行での一致は 1,428 件中 475 件（約 33%）だった。大半は 1 つの原因でパッケージ全体が止まっていた。

| ライブラリ | 一致 / 件数 | 残る原因 |
|---|---|---|
| validator v10.30.6 | 322 / 328 | ホストの構造体を元にした型の `reflect`、本体のない `cpuid` など |
| urfave/cli v3.17.0 | 340 / 343 | `testing/synctest`（2 件）、`go build` の実行（1 件） |
| zerolog v1.35.1 | 306 / 309 | テスト自身のバイナリの起動（2 件）、`net.ListenUnixgram` |
| decimal v1.6.0 | 139 / 139 | |
| afero v1.16.1 | 131 / 131 | |
| gorilla/websocket v1.5.3 | 52 / 54 | `go.mod` の `go` の行による `rand.Seed` の違い、`httptrace` の `ConnectDone` が呼ばれない |
| golang-lru v2.0.7 | 33 / 33 | |
| godotenv v1.5.1 | 24 / 24 | |
| go-multierror v1.1.1 | 23 / 24 | 未調査 |
| pkg/errors v0.9.1 | 19 / 19 | |
| 合計 | 1,389 / 1,404（98.9%） | |

- 1 パッケージ 60 秒で打ち切った。websocket だけは HTTPS のテストに時間がかかるので 110 秒にした。
- 時間のかかるテスト 11 件（decimal 8、golang-lru 1、websocket 2）は除いた。この 11 件を不一致として数えると 98.2%。
- `go test` 自体が手元の環境で失敗するテストは除いた。pkg/errors の 13 件が最も多い。
- 直したライブラリの一致率なので、終わりの条件の判定には使わない。

直したもののうち、止まらずに違う答えを返していたのは次のとおり。

| 再現 | 誤り |
|---|---|
| `x.Lsh(x, 131)`、700 ビット以上の `x.Mul(x, x)`（`x` は `*big.Int`） | 計算結果が違う。v0.2.0 にもある |
| `c, err := f(); c = nil` の後の `c == nil`（`c` は interface） | `false` |
| `ctx, _ := context.WithTimeout(parent, d); ctx.Value(k)`（`WithCancel` なども同じ） | `parent` が持つ値が `nil` になる。v0.2.0 にもある |
| `reflect.DeepEqual(time.Time{}, reflect.Zero(t).Interface())` | `false` |
| `any(p) == any(p)`（`p` は `*time.Time`） | `false` |
| `io.Copy(w, r)`（`w` はスクリプトの型で `ReadFrom` を持つ） | `ReadFrom` を呼ばない |
| `reflect.ValueOf(&b).Elem().SetUint(0xba00…)`（`b` は `uint8`） | 8 ビットに切り詰めない |
| `text/template` に渡した値の、テンプレートが名前を挙げていないメソッド | すべて呼ばれる |

ほかに、`TestMain`、`runtime.Callers` の位置と関数名、`crypto.SHA256.New()`、`&os.Stderr` への代入、`*(*uint64)(unsafe.Pointer(&b[0])) = x` を使えるようにした。`httptest.NewTLSServer` による HTTPS と HTTP/2 も通信できる。1 回の接続にかかる時間は約 5 秒。

## 8. さらに別の 10 ライブラリの結果

終わりの条件をもう一度測った。最初の実行での一致は 2,391 件中 1,698 件（71.0%）で、前の 10 ライブラリの約 33% より高いが、90% には届いていない。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| go-toml v2.4.3 | 1,028 / 1,049 | 1,045 / 1,048 | 大きいデータを読むテストが 60 秒で終わらない（3 件） |
| echo v4.16.6 | 63 / 568 | 567 / 567 | |
| expr v1.18.2 | 331 / 452 | 443 / 452 | 5 万を超える深さの入れ子、時間切れとメモリの使いすぎ、`reflect.Value` の種類を書き換えるテスト |
| participle v2.1.4 | 119 / 122 | 121 / 122 | `reflect.StructField` を埋め込んだ構造体を `reflect` で読む |
| go-diff v1.4.5 | 52 / 54 | 53 / 53 | |
| jwt v5.4.0 | 22 / 49 | 49 / 49 | |
| cron v3.0.1 | 48 / 48 | 48 / 48 | |
| color v1.19.0 | 22 / 22 | 22 / 22 | |
| sjson v1.2.12 | 2 / 16 | 15 / 15 | |
| backoff v5.0.3 | 11 / 11 | 11 / 11 | |
| 合計 | 1,698 / 2,391（71.0%） | 2,374 / 2,387（99.5%） | |

- 1 パッケージ 60 秒で打ち切った。
- 修正後の件数からは、極端に時間のかかるテスト 4 件（echo、go-diff、go-toml、sjson に 1 件ずつ）を除いた。この 4 件を不一致として数えると 99.3%。
- 修正後の値は、直したライブラリの一致率なので、終わりの条件の判定には使わない。

最初の不一致の大半は、echo と sjson が使う `unsafe`（文字列とバイト列の読み替え）、jwt の P-256 と RSA の計算、expr のパッケージの初期化の 3 か所で止まっていた。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤りで、ライブラリに限らず普通のコードでも起きる。

| 再現 | Go | minigo |
|---|---|---|
| `fmt.Println(struct{ d time.Duration }{5})`（非公開フィールドの値の `String` を呼ぶ） | `{5}` | `{5ns}` |
| `os.Stdout = f; fmt.Println("x")` | `f` に書く | 元の出力に書く |
| `reflect.DeepEqual(M(m), M{"c": 1})`（`type M map[string]int`） | `true` | `false` |
| `any(complex64(c)) == any(complex64(1+2i))`（`c` は値が `1+2i` の変数） | `true` | `false` |
| `reflect.TypeOf(ctx).Implements(contextType)` | `true` | `false` |
| `v.Set(reflect.ValueOf([]string{"a"}))` の後の、`type L []string` のフィールドの型 | `L` | `[]string` |
| `v.SetString("x")` などの後の、同じ値との `==` | `true` | `false` |
| `json.Marshal(T{})`、`reflect.TypeOf(t).NumMethod()`（`type T time.Time`） | `{}`、`0` | 時刻の文字列、`43` |
| `fmt.Sprintf("%p", &s.f)` を 2 回 | 同じ | 違う |

ほかに、go-spew が `reflect.Value` の内部を書き換える方法に対応した。testify の失敗したテストが、期待値との差分を出さずに止まることはなくなった。書き換えで外せるのはスクリプトの値の制限だけで、host の値の非公開フィールドは、数値や文字列の写しだけを読める。呼び出しの深さの上限は 1 万から 5 万にした。

## 9. v0.3.0 を出す条件

次の両方がそろったら出す。それまでは API と出力の形を変えてよい。

1. まだ試していない 10 ライブラリの、最初の実行での一致が 90% 以上になる。
2. `minigo inspect` を実際の作業で使い、出力の形を変える必要がなくなる。
