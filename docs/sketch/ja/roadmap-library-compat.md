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

## 9. 3 回目の 10 ライブラリの結果

終わりの条件を 3 度目に測った。最初の実行での一致は 1,977 件中 849 件（42.9%）で、前回の 71.0% より低い。gin と lo の 2 つが件数の 6 割を占め、どちらも多くのテストが同じ箇所で止まった。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| gin v1.13.0 | 46 / 666 | 663 / 666 | QUIC が使う `syscall.Utsname`（2 件）、`os.NewFile`（1 件） |
| lo（master、9996d8ff5bfc） | 188 / 526 | 526 / 526 | |
| gods v2.0.0-alpha | 364 / 411 | 411 / 411 | |
| viper v1.21.0 | 95 / 96 | 96 / 96 | |
| mimetype v1.4.17 | 62 / 72 | 65 / 72 | 判定の関数を約 1,300 万回呼ぶテストが 60 秒で終わらず、後ろの 6 件が動かない |
| ini v1.68.0 | 0 / 62 | 62 / 62 | |
| go-runewidth v0.0.34 | 3 / 50 | 4 / 50 | 110 万文字の表を 7 回調べるテストが 60 秒で終わらず、後ろの 45 件が動かない |
| copier v0.4.0 | 47 / 47 | 47 / 47 | |
| golang.org/x/sync v0.25.0 | 26 / 29 | 27 / 29 | テスト自身のバイナリの起動（2 件） |
| doublestar v4.10.9 | 18 / 18 | 18 / 18 | |
| 合計 | 849 / 1,977（42.9%） | 1,919 / 1,977（97.1%） | |

- 1 パッケージ 60 秒で打ち切った。遅いテストは除いていない。
- 修正後の値は、直したライブラリの一致率なので、終わりの条件の判定には使わない。
- QUIC は OS の機能を直接呼ぶ。実行の制限をすり抜けられるようになるので対応しない。

最初の不一致の大半は次の 4 か所で止まっていた。

- lo: 型を省いたジェネリックな関数を、ほかの関数に引数として渡す。
- gin: protobuf、MessagePack、BSON、JSON の各ライブラリが、`unsafe` で interface の値の中や構造体の先頭のフィールドを読み書きする。
- ini: go 1.16 以前の `go.mod` には、間接的に必要なモジュールが書かれていない。
- gods と gin: ジェネリックな型や深い再帰で処理が遅く、時間切れになる。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `s[0].n.Inc()`（`n` は `type N int` のフィールド、`Inc` はポインタのメソッド）。`get().n.Inc()`、`pkg.V.n.Inc()` も同じ | `s[0].n` が増える | 増えない。v0.2.0 と v0.2.1 にもある |
| `[reflect.Bool + 1]int` の長さ | `2` | `0` |
| `var p atomic.Pointer[T]; p.CompareAndSwap(nil, x)` | `true` | `false` |
| `v := <-ctx.Done()`（取り消し済み） | `struct{}{}` | `nil` |
| `any((*A)(nil)) == any((*B)(nil))` | `false` | 型引数で作った nil では `true` |
| `reflect.ValueOf(reflect.TypeOf(x)).Pointer()` を違う型で比べる | 違う | 同じ |

パッケージ変数の `sync.Pool` の `New` と、`template.FuncMap` の関数は、`Engine.Call` の 2 回目から動かなかった。変数を初期化した実行に結びついたままだったためで、`minigo` を組み込んだプログラムでも起きる。今は呼び出した側の実行で動く。`io.LimitReader` のように、ホストの関数へ渡したスクリプトの値を変数に残した場合は、まだ「process exited」で止まる。

ほかに、自作の `context.Context` を `context.WithCancel` などに渡せるようにした。`minigo test` の `--timeout` は、通信を待っているテストにも効く。

速さも 2 か所を直した。

| 対象 | 前 | 後 | 原因 |
|---|---|---|---|
| gods の `TestBTreeRemove9` | 72 秒 | 12 秒 | ジェネリックな要素の型を代入のたびに作り直していた |
| gin の `TestEngineHandleContextManyReEntries` | 64 秒 | 4 秒 | `t.Helper` が呼び出しの全体を毎回たどっていた |

## 10. 4 回目の 10 ライブラリの結果

終わりの条件を 4 度目に測った。最初の実行での一致は 1,854 件中 1,241 件（66.9%）で、90% には届かない。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| bitset v1.30.3 | 118 / 169 | 118 / 169 | 10 万回の乱数のテストが 60 秒で終わらず、後ろの 49 件が動かない |
| bluemonday v1.0.27 | 56 / 56 | 56 / 56 | |
| cors v1.11.1 | 16 / 16 | 16 / 16 | |
| go-cache | 71 / 73 | 73 / 73 | |
| hcl | 155 / 158 | 157 / 158 | |
| regexp2 | 135 / 481 | 115 / 481 | 全 Unicode の文字を調べるテストが 60 秒で終わらず、後ろの約 360 件が動かない |
| tablewriter | 176 / 177 | 176 / 177 | テスト自身のバイナリの起動 |
| testify | 278 / 457 | 381 / 457 | 100 万要素のスライスを調べるテストが 60 秒で終わらず、後ろの 75 件が動かない |
| uniseg | 34 / 34 | 34 / 34 | |
| zap | 202 / 233 | 228 / 233 | スクリプトのチャネルを入れた `time.Ticker`（4 件）、時間の測り方に頼るテスト（1 件） |
| 合計 | 1,241 / 1,854（66.9%） | 1,354 / 1,854（73.0%） | |

- 1 パッケージ 60 秒で打ち切った。遅いテストは除いていない。
- 正しさだけを見るため、遅いテスト 21 件と、名前の似た速いテスト 12 件の計 33 件を除き、制限を 5 分にすると、1,821 件中 1,801 件（98.9%）が一致する。bitset は 163 / 163、regexp2 は 455 / 457、testify は 443 / 454。regexp2 の残り 2 件はメモリの確保の回数を比べるテスト。testify と hcl の残りの多くは、名前にアドレスが入るサブテストで、実行のたびに名前が変わる。
- regexp2 の値が下がったのは、前はすぐに止まっていたテストが動くようになり、60 秒を先に使い切るため。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `v := f()`（`f` の結果の型は interface）のあとで `v` に別の型の値を入れる。`v := s[0]`、`v := x.F`、`v := *p`、`range` の変数も同じ | どの型でも入る | 最初の値の型に固定され、変換されるか止まる |
| `go.mod` が go 1.21 以前のモジュールで、ループの変数をクロージャやポインタで残す | 全部の回で同じ変数 | 回ごとに別の変数 |
| `go.mod` が go 1.20 以前のモジュールの `panic(nil)` | `recover()` は `nil` | `*runtime.PanicNilError` |
| `reflect.DeepEqual(f, f)`（`nil` でない関数） | `false` | `true` |
| 型引数のある関数の `make([]T, n)`（`T` は `byte`）を `bytes.NewBuffer(b[:0])` に渡して書く | `b` に書かれる | `b` は変わらない |
| `fmt.Printf("%T", fmt.Errorf("%w", err))` | `*fmt.wrapError` | 別の名前 |

ほかに、次のものが動くようになった。

- 数値のスライスを `unsafe.Slice` で別の型のスライスとして見る処理。ただし、読むだけだとコードから分かる場合に限る。書くかもしれない場合は、これまでどおり止まる。
- 自分で作った `new(testing.T)`、`testing.AllocsPerRun`（値はいつも 0）、`reflect.Value.Call` の中での `t.FailNow` と `t.Skip`。
- `runtime.Frame`、`runtime.Frames`、`runtime.Func`、`time.Timer`、`time.Ticker` の型、`debug.SetGCPercent` など。
- 型引数を一部だけ書いた `F[box](v)` で、残りを `P interface{ *T }` のような制約から決めること。

## 11. 5 回目の 10 ライブラリの結果

終わりの条件を 5 度目に測った。最初の実行での一致は 1,323 件中 973 件（73.5%）で、90% には届かない。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| json-iterator v1.1.12 | 149 / 223 | 165 / 222 | スライスや map の内部の形を `unsafe` で直接読み書きする処理、呼び出しの深さの上限 |
| btree v1.1.3 | 10 / 20 | 20 / 20 | |
| xxhash v2.3.0 | 7 / 8 | 7 / 8 | `plugin.Open` を使うテスト |
| squirrel v1.5.4 | 140 / 140 | 140 / 140 | |
| sprig v3.3.0 | 4 / 168 | 162 / 163 | nil のポインタがテンプレートの関数に型のない nil で届く |
| objx v0.9.0 | 284 / 284 | 284 / 284 | |
| schema v1.4.1 | 63 / 68 | 68 / 68 | |
| ulid v2.1.2 | 5 / 29 | 22 / 22 | |
| go-pretty v6.10.0 | 298 / 370 | 362 / 368 | OS の機能の直接の呼び出し（4 件）、途中の表示を捉える速さが要るテスト（2、3 件。どれになるかは実行ごとに変わる） |
| go-querystring v1.2.0 | 13 / 13 | 13 / 13 | |
| 合計 | 973 / 1,323（73.5%） | 1,243 / 1,308（95.0%） | |

- 最初の計測は 1 パッケージ 60 秒で打ち切った。`go test` でも失敗する json-iterator の 5 件は、どちらの計測からも除いた。
- 修正後の計測では、1 件で 12 秒を超えるなどの遅いテスト 15 件を除き、制限を 90 秒にした。暗号の計算と乱数を大量に回すテストが多く、止まってはいない。内訳は ulid が 7 件、sprig が 5 件、go-pretty が 2 件、json-iterator が 1 件。
- 修正後の値は、直したライブラリの一致率なので、終わりの条件の判定には使わない。
- OS の機能を直接呼ぶ処理は、実行の制限をすり抜けられるようになるので対応しない。

最初の不一致の大半は、次の理由で止まっていた。

- sprig: パッケージが `any` という名前の関数を持っていて、ほかのパッケージの `any` 型まで隠れていた。
- btree、ulid、go-pretty: 1 つのテストが止まるか遅いために、後ろのテストが動かなかった。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `json.NewEncoder(w).Encode("a")`（定数を直接渡す）。v0.2.1 にもある | `"a"` | `{"V":{},"Rune":false,...}` という minigo の内部の値 |
| `[]int{n, set(&n)}`（`set` は `n` を 5 にして 1 を返す） | `[5 1]` | `[0 1]` |
| `a[i], i = set(&i), 2`（`set` は `i` を 5 にする） | `a[5]` に入る | `a[0]` に入る |
| `y := make([]int, 1); y = nat{3}`（`type nat []int`）のあとの `%T` | `[]int` | `main.nat` |
| テンプレートに渡した map の中の map に、実行のあとで値を足す | 元の map から見える | 見えない |
| テンプレートの関数が、引数のスライスや map に書く | 元の値が変わる | 変わらないことがある |
| 空で nil でないスライスの `unsafe.SliceData(s) == nil` | `false` | `true` |

ほかに、次のものが動くようになった。

- テンプレートから、スクリプトの値の引数のあるメソッドと、関数のフィールドを呼ぶこと。
- `go.mod` が go 1.23 以前のモジュールの `rand.Seed`。
- 埋め込んだ構造体のフィールドを `reflect` の `FieldByName` で引くこと。
- `syscall.Conn` と `syscall.RawConn` の型。

## 12. v0.3.0 を出す条件

次の両方がそろったら出す。それまでは API と出力の形を変えてよい。

1. まだ試していない 10 ライブラリの、最初の実行での一致が 90% 以上になる。
2. `minigo inspect` を実際の作業で使い、出力の形を変える必要がなくなる。

## 13. 6 回目の 10 ライブラリの結果

終わりの条件を 6 度目に測った。最初の実行での一致は 283 件中 209 件（73.9%）で、90% には届かない。ただし 10 個のうち 7 個は最初から全部一致し、不一致 74 件のうち 65 件は blackfriday が起動しなかったことによる。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| fatih/color v1.19.0 | 22 / 22 | 22 / 22 | |
| golang-jwt v5.4.0 | 49 / 49 | 49 / 49 | |
| rs/xid v1.6.0 | 28 / 28 | 28 / 28 | |
| msgpack v5.4.1 | 25 / 33 | 32 / 33 | 名前つきの byte 型を要素に持つスライスの `reflect.Value.Bytes` |
| envconfig v1.4.0 | 40 / 40 | 40 / 40 | |
| securecookie v1.1.2 | 13 / 13 | 13 / 13 | |
| blackfriday v2.1.0 | 0 / 65 | 65 / 65（`-short`） | `-short` なしでは入力の全部分文字列を変換するので、遅いテストが 1 件 40 秒を超える |
| strcase v0.3.0 | 13 / 13 | 13 / 13 | |
| hashstructure v2.0.2 | 10 / 10 | 10 / 10 | |
| gobwas/glob v1.1.0 | 9 / 10 | 9 / 10 | 1 回の照合が 5 ミリ秒以内に終わることを確かめるテスト |

- 計測の条件は §11 と同じで、1 パッケージ 60 秒で打ち切った。
- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `var x any = "a"` のあとの `switch any(&x).(type)` | `case *any` に入る | `case *string` に入る |
| `s := "a"` のあとの `any(&s).(*any)` | 失敗する | 成功する |
| `error` で呼んだ generic な関数を、続けて `interface{ Error() string }` で呼ぶ | 別の型として動く | `error` として動く |
| `reflect.ValueOf([]byte(nil)).Bytes() == nil` | `true` | `false` |
| `type B []byte` の値の `reflect.Value.Bytes()` の `%T` | `[]uint8` | `main.B` |

初めの 2 つは、`Scan(dest ...any)` や `Decode(v any)` のように、行き先のポインタを型 switch で分ける関数に、interface 型の変数へのポインタを渡すと起きる。

ほかに、次のものが動くようになった。

- `go.mod` に go の版の指定がないか 1.17 以前のとき、パッケージの関数と同じ名前の引数や変数に添字をつけること（blackfriday）。
- `testing.InternalTest`（古い testify の `suite`）。

## 14. 7 回目の 10 ライブラリの結果

終わりの条件を 7 度目に測った。最初の実行での一致は 1,378 件中 996 件（72.3%）で、90% には届かない。10 個のうち 7 個は最初から全部一致した。不一致 382 件のうち 369 件は、jsonparser が途中で時間切れになったこと（238 件）と、mergo で minigo ごと落ちたこと（131 件）による。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| robfig/cron v3.0.1 | 48 / 48 | 48 / 48 | |
| imdario/mergo v1.1.0 | 18 / 149 | 149 / 149 | |
| gofrs/uuid v5.5.1 | 16 / 29 | 28 / 29 | UUID を 1,000 万個作るテスト |
| valyala/fastjson v1.6.10 | 41 / 41 | 41 / 41 | |
| buger/jsonparser v1.8.0 | 781 / 1,019 | 1,015 / 1,019 | 数 MB から 100 MB の入力を 1 バイトずつ読むテスト |
| mitchellh/go-wordwrap v1.0.1 | 1 / 1 | 1 / 1 | |
| gosimple/slug v1.15.0 | 10 / 10 | 10 / 10 | |
| jinzhu/inflection v1.0.0 | 14 / 14 | 14 / 14 | |
| jinzhu/now v1.1.5 | 7 / 7 | 7 / 7 | |
| mattn/go-shellwords v1.0.18 | 60 / 60 | 60 / 60 | |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の gofrs/uuid と jsonparser は、残る原因のテストを除いて測った。除かないと、1 つの遅いテストが同じパッケージの後ろのテストを時間切れにする。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| 非公開フィールドの map の `reflect.Value.SetMapIndex` | panic | 書き換わる |
| 非公開フィールドから取り出した値の `Call`、`Send`、`Recv`、`Close`、`reflect.Append`、`reflect.Copy` | panic | 動く |
| 非公開フィールドの map の `MapIndex(k).CanInterface()` | `false` | `true` |
| `for range map[complex128]int{complex(math.NaN(), 0): 1}` | 1 回まわる | 1 回もまわらない |

ほかに、次のものが動くようになった。

- `a = &a` のように自分を含む値の `reflect.TypeOf` と `reflect.ValueOf`。minigo ごと落ちていた。
- map、チャネル、関数、スライスの `reflect.Value.UnsafePointer` の結果を、`unsafe.Pointer` の変数やフィールドに入れて比べること。map、チャネル、関数のものは見分けるためだけに使え、そこからメモリーを読もうとすると止まる。
- `net.Interface{Index: 1}` と `template.ExecError{Name: "a"}` のリテラル。

## 15. 8 回目の 10 ライブラリの結果

終わりの条件を 8 度目に測った。最初の実行での一致は 1,601 件中 1,237 件（77.3%）で、90% には届かない。不一致 364 件のうち 348 件は、pongo2（127 件）と gomarkdown（221 件）による。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| asaskevich/govalidator v12.0.0 | 151 / 151 | 151 / 151 | |
| jessevdk/go-flags v1.6.1 | 134 / 140 | 134 / 140 | 端末の幅を `unix.IoctlGetWinsize` で読むヘルプのテスト |
| deckarep/golang-set v3.0.0 | 104 / 106 | 106 / 106 | |
| flosch/pongo2 v8.2.0 | 248 / 375 | 372 / 375 | 処理時間の上限を確かめるテスト |
| sony/gobreaker v2.4.0 | 9 / 9 | 9 / 9 | |
| gomarkdown/markdown bcd2744 | 230 / 451 | 244 / 451 | 大きな入力を 2 秒以内に読むテストと、それによる時間切れ。深い入れ子のテスト 1 件は呼び出しの深さの上限（50,000） |
| araddon/dateparse 6b43995 | 8 / 9 | 9 / 9 | |
| alecthomas/kingpin v2.4.0 | 121 / 121 | 121 / 121 | |
| cbroglie/mustache v1.4.2 | 20 / 20 | 20 / 20 | |
| thoas/go-funk v0.9.3 | 212 / 219 | 219 / 219 | |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の合計は 1,601 件中 1,385 件（86.5%）。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| nil の `*time.Time` や nil のインターフェースを埋め込んだ構造体の `json.Marshal` | nil ポインターの panic | `{"Time":null}` |
| 関数の中で宣言した型 `Foo` で、`reflect.MapOf(Foo, struct{})` から作った map の `.(map[Foo]struct{})` | 成功 | 失敗 |
| `reflect.TypeOf(&now).NumMethod()`（`now` は `time.Now()`） | `47` | `0` |
| `time.Local = time.UTC` の後の `time.Unix(0, 0).Location()` | `UTC` | `Local` |

ほかに、次のものが動くようになった。

- `MarshalJSON`、`UnmarshalJSON`、`Read` などをホストの関数から呼ばれたときの panic を、スクリプトの `recover` で受け取ること。
- `reflect.MakeFunc` で作った関数の型と、要素が `reflect.Value` や `reflect.Type` のスライスや map の型。
- 埋め込んだホストの型から昇格したメソッドを、`reflect` の `NumMethod`、`Method`、`Implements` で見ること。
- ポインターを渡したときの、総称インターフェースの型引数の推論。
- 自分を含むスライスやポインターを型引数の推論に渡すこと。minigo ごと落ちていた。
- `os.Root`、`os.OpenRoot`、`os.OpenInRoot`。開けるのは、minigo に許可したディレクトリーの中だけ。
- `minigo test` の `t.Chdir`。
- `minigo test` で、外部テストパッケージの初期化が、最初のテストより前に終わること。

## 16. 9 回目の 10 ライブラリの結果

終わりの条件を 9 度目に測った。最初の実行での一致は 1,503 件中 973 件（64.7%）で、90% には届かない。不一致 530 件のうち 407 件は cbor によるもので、1 つの原因でパッケージの初期化が止まり、1 件も実行されなかった。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| go-ozzo/ozzo-validation v4.7.0 | 142 / 144 | 143 / 144 | フィールドのアドレスが、構造体のアドレスとオフセットの和にならない |
| jmespath/go-jmespath v0.4.0 | 32 / 32 | 32 / 32 | |
| evanphx/json-patch v5.9.11 | 35 / 35 | 35 / 35 | |
| gocarina/gocsv v1.0.2 | 76 / 144 | 144 / 144 | |
| beevik/etree v1.8.1 | 14 / 48 | 47 / 48 | 10 万回の無作為な入力のテスト 1 件は、時間がかかるので外した |
| alexflint/go-arg v1.6.1 | 236 / 236 | 236 / 236 | |
| fxamacker/cbor v2.10.0 | 0 / 407 | 399 / 407 | 数百万要素の入力の 5 件は、時間がかかるので外した。ほかは 65,535 段の入れ子（呼び出しの深さの上限は 50,000）と、32 ビットのシグナリング NaN |
| vektah/gqlparser v2.5.67 | 123 / 140 | 127 / 140 | 大きなクエリの手数を数えるテストと、それによる時間切れ。2 件は外した |
| aymerick/raymond v2.0.2 | 25 / 25 | 25 / 25 | |
| teambition/rrule-go v1.8.2 | 290 / 292 | 292 / 292 | |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の合計は 1,503 件中 1,480 件（98.5%）。外した 8 件は一致に数えていない。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `s[m-1 : m]`（`m` は `time.Month`） | その範囲 | `s` の全体 |
| `type plain T` で変換したポインターへの `json.Unmarshal(b, (*plain)(t))` | `T` のメソッドを呼ばない | 自分を呼び続ける |
| 関数の中の `type Alias T` を `*Alias` として埋め込んだ構造体の JSON | フィールドが外側に並ぶ | 読むと失われ、書くと入れ子になる |
| `MarshalJSON` を持つスライスや map が nil のときの `json.Marshal` と `slog` | メソッドを呼ぶ | `null` |
| テンプレートの `{{.P}}`（`P` は `*int` や `*string`） | 指す値 | `{4 <nil> false false <nil>}` のような内部の値 |
| テンプレートの `{{.S}}`（`S` は `String` を持つ `type Status int`） | `String` の結果 | 数字 |
| `reflect` の `OverflowFloat(math.Inf(1))`（`float32`） | `false` | `true` |
| `reflect.MakeSlice` や `reflect.Append` の後に長さを容量まで伸ばしたときの要素 | ゼロ値 | 無効な値 |

ほかに、次のものが動くようになった。

- `reflect` の `MakeChan`、`VisibleFields`、`Swapper` と、型 `reflect.Method`。
- `time.Month` や `reflect.Kind` のような型の値での、シフト、スライスの範囲、`for i := range m`。
- `encoding/csv` の型とエラー。`csv.Writer` を埋め込むこと。
- 組み込みで用意しているパッケージに足りなかった名前。Go のソースと比べて数え、`strings.Replacer`、`io.PipeReader`、`os.Signal`、`net.MX`、`runtime.TypeAssertionError`、`template.HTMLEscape` など約 40 個を足した。プロセスを始めたり止めたりするもの（`os.FindProcess` など）は足していない。

## 17. 10 回目の 10 ライブラリの結果

終わりの条件を 10 度目に測った。最初の実行での一致は 1,378 件中 713 件（51.7%）で、90% には届かない。不一致 665 件のうち 632 件は ojg によるもので、`unsafe` でインターフェース値の中身を見る nil の判定が、ほとんどのテストを止めていた。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| andybalholm/cascadia v1.3.5 | 11 / 11 | 11 / 11 | |
| gertd/go-pluralize v0.2.1 | 10 / 10 | 10 / 10 | |
| ohler55/ojg v1.28.10 | 281 / 913 | 912 / 913 | `debug.Stack()` の最後の行が `testing.go` にならない |
| itchyny/gojq v0.12.21 | 49 / 64 | 59 / 64 | コマンドのテストは、全部の場合を 1 件の中で実行し、170 秒で終わらない |
| hjson/hjson-go v4.7.1 | 71 / 72 | 71 / 72 | 3 秒以内に終わることを確かめるテストが、少し間に合わない |
| subosito/gotenv v1.6.0 | 23 / 26 | 26 / 26 | |
| xeipuuv/gojsonschema v1.2.0 | 20 / 20 | 20 / 20 | |
| nicksnyder/go-i18n v2.7.0 | 70 / 72 | 72 / 72 | |
| leodido/go-urn v1.5.0 | 16 / 16 | 16 / 16 | |
| huandu/go-sqlbuilder v1.49.1 | 162 / 174 | 163 / 174 | go-clone が、構造体をバイト列として写す |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の合計は 1,378 件中 1,360 件（98.7%）。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。
- gotenv の `TestScanner` と gojsonschema の `TestFormats` は `go test` でも失敗するので、件数に入れていない。

止まらずに違う答えを返していたのは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `s[l.pos-1 : l.scan()]`（`scan` が `pos` を進める） | 呼ぶ前の `pos` | 進んだ後の `pos` |
| `type Tag Inner`（構造体）をキーにした map の `range` | キーは `Tag` | キーは `Inner` |
| `d := 3 * time.Second` の後の `*(*int64)(&d)` | `int64` の 3000000000 | `time.Duration` の 3s |
| 同じ `d` への `atomic.AddInt64((*int64)(&d), 5)` | `d` は `time.Duration` のまま | `d` が整数になる |
| `any(&p).(fmt.Stringer)`（`p` は `String` を持つ型へのポインタ） | 満たさない | 満たす |
| 同じ `&p` の `%T` | `**main.S` | `*main.S` |
| `v[1:]`（`v` は `json.Number` や `type S string`） | 型は `v` と同じ | 型は `string` |
| `&s[0]` をキーにした map を、`s[0] = struct{}{}` の後に引く（`s` は `[]any`） | 見つかる | 見つからない |
| `reflect.ValueOf(s[:0]).UnsafePointer()` | `s` の先頭と同じ | 違う |

ほかに、次のものが動くようになった。

- `unsafe` でインターフェース値の 2 語を `uintptr` として読むこと。`reflect` で得た構造体の番地に、フィールドのオフセットを足して読み書きすること。`[]any` を、別のインターフェース型のスライスとして読むこと。
- `var p *any = &s[0]` を、`s[0]` が構造体を持つときにも行うこと。
- `template.HTML` の値への `len`、添字、部分文字列。
- go 1.17 以前のモジュールで、`pkg.Table[x>>pkg.Shift]` を型引数と取り違えてビルドを止めていたのを直した。

## 18. 11 回目の 10 ライブラリの結果

終わりの条件を 11 度目に測った。最初の実行での一致は 1,567 件中 570 件（36.4%）で、90% には届かない。ただし 10 個のうち 7 個は、最初から全件が一致した。不一致 997 件のうち 917 件は goja（JavaScript の処理系）によるもので、数値を別の型へのポインタで読み書きする `unsafe` が、ほとんどのテストを止めていた。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| mitchellh/copystructure v1.2.0 | 18 / 51 | 51 / 51 | |
| pmezard/go-difflib v1.0.0 | 14 / 14 | 14 / 14 | |
| yosssi/gohtml（2020-10-13） | 23 / 23 | 23 / 23 | |
| google/shlex（2019-12-02） | 4 / 4 | 4 / 4 | |
| ryanuber/columnize v2.1.2 | 15 / 15 | 15 / 15 | |
| Knetic/govaluate v3.0.0 | 35 / 35 | 35 / 35 | |
| google/jsonschema-go v0.4.4 | 51 / 51 | 51 / 51 | |
| huandu/xstrings v1.8.1 | 74 / 74 | 74 / 74 | |
| yuin/gopher-lua v1.1.2 | 30 / 77 | 36 / 77 | `TestLua` が 170 秒で終わらず、後の 39 件が実行されない |
| dop251/goja（2026-12-28） | 306 / 1,223 | 1,212 / 1,223 | 型つき配列を `unsafe.Slice` で別の数値型として書くこと、GC を待つテスト、深い入れ子 |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。gohtml は `go.mod` がないので、`go mod tidy` で補ってから測った。
- 修正後の合計は 1,567 件中 1,515 件（96.7%）。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。
- gopher-lua の `TestLua` は Lua 自身のテスト一式を流すもので、`go test` でも 2.5 秒かかる。これだけを除いて測ると 76 件中 74 件が一致する。残る 2 件は、GC の後のファイナライザを待つものと、`os.ProcAttr` を使うもの。

違う答えを返していたもの、回復できるはずの panic で止まっていたものは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `make([](*int), 1)`（要素の型を括弧で囲む） | 要素は nil のポインタ | 要素は整数の 0 |
| `slices.DeleteFunc(s, f)` の `f` が起こした panic の `recover` | 回復できる | プログラムが止まる |
| `reflect.MakeFunc` で作った関数を直接呼ぶとき、`reflect.Value.Fields()` を `range` で回すときの panic の `recover` | 回復できる | プログラムが止まる |
| `p := (*uint32)(unsafe.Add(…))`（バイト列の途中）を取っておいて読む | 4 バイトの値 | 先頭の 1 バイトの値 |
| `(*P)(unsafe.Pointer(&x))` と `&x` を `any` で比べる、map のキーにする | 同じ | 違う |
| `type C chan V` の値を `chan V` の変数、フィールド、要素に入れた後の型 | `chan V` | `C` |
| `reflect.MakeFunc` の関数が返す `reflect.ValueOf(err).Convert(errorType)` | `err` | nil |

ほかに、次のものが動くようになった。

- `reflect.Select` と `reflect.SelectCase`。`iter.Pull` に `reflect.Value.Seq` の結果を渡すこと。
- 数値や真偽値の変数を、別の数値型のポインタや `*[4]byte` として取っておき、読み書きすること。`*iface` として取っておいたインターフェース値の 2 語を書き換えること。
- `any` に入れた `reflect.StructField`、`reflect.Value`、`reflect.Method` の型アサーション。
- 組み込みの `print` と `println` にポインタや map を渡したときに、中身ではなく番地を出すこと。循環した値を渡すと、minigo のプロセスごと落ちていた。

## 19. 12 回目の 10 ライブラリの結果

終わりの条件を 12 度目に測った。最初の実行での一致は 759 件中 503 件（66.3%）で、90% には届かない。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| caarlos0/env v11.4.2 | 116 / 117 | 117 / 117 | |
| magiconair/properties v1.19.0 | 99 / 101 | 100 / 101 | 制限時間を持つテスト（`TestExpansionTooLarge`） |
| cockroachdb/apd v3.2.3 | 32 / 88 | 83 / 88 | `TestGDA` が 170 秒で終わらない |
| alecthomas/chroma v3.1.1 | 91 / 129 | 116 / 129 | `TestCompileAllRegexes` が 136 秒かかり、後の件が時間切れになる。1 件は 2 秒の制限を持つ |
| tidwall/btree v2.0.0 | 0 / 87 | 0 / 87 | 最初のテストから順に、数万件の出し入れを繰り返す（`go test` でも 46 秒） |
| hashicorp/go-immutable-radix v2.1.0 | 0 / 30 | 0 / 30 | 最初の `TestRadix_HugeTxn`（`go test` でも 3.6 秒）が終わらない |
| tidwall/pretty v1.4.0 | 2 / 15 | 2 / 15 | `TestRandom` が終わらない |
| charmbracelet/lipgloss v2.1.2 | 156 / 158 | 156 / 158 | `unsafe.Slice` の結果を別の名前つきスライス型として返す |
| PaesslerAG/gval v1.2.4 | 7 / 12 | 12 / 12 | |
| invopop/jsonschema v0.14.0 | 0 / 22 | 22 / 22 | |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の合計は、10 個を同時に測って 759 件中 606 件（79.8%）。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。chroma と gval には時間の制限を持つテストがあり、単独で測り直すと 1 件ずつ増える。表はその値。
- 時間のかかるテスト 5 件（apd の `TestGDA`、chroma の `TestCompileAllRegexes`、btree の `TestMapBasic1`、go-immutable-radix の `TestRadix_HugeTxn`、pretty の `TestRandom`）を除いて測ると、754 件中 659 件が一致する。apd、go-immutable-radix、pretty は全件が一致する。残る不一致のうち 86 件は btree で、どのテストも数万件の出し入れを繰り返す。

違う答えを返していたもの、止まっていたものは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `func (t *S) MarshalJSON()` の中の `type Alt S; json.Marshal((*Alt)(t))` | `Alt` のフィールドを書く | 元の `MarshalJSON` を 5 万回まで呼び続ける。形によってはプロセスごと落ちる |
| `type T M`（`M` は `String` や `MarshalJSON` を持つ map、スライス、配列）の値を fmt や json に渡す | `T` はメソッドを持たない | `M` のメソッドを呼ぶ |
| `(*T)(p)` を fmt に渡す | `T` のメソッドだけを見る | `p` の型の `String` を呼ぶ |
| `(*T)(p)` を reflect に渡し、`Elem().Interface()` を型アサーションする | `T` | `p` の型 |
| フィールドのタグだけが違う型への `*(*T)(p)`、`make(T)`（`type T M`） | 動く | 止まる |
| `fmt.Sscan(s, &x)` の `x` の型が `Scan` メソッドを持つ | `Scan` を呼ぶ | 呼ばず、`x` を壊すことがある |
| `const words = 128 / bits.UintSize; [words]T` の長さ | 2 | 64 |
| `reflect.New(reflect.TypeOf(time.Second))` で作った変数と `time.Duration` の `==`、`reflect.DeepEqual` | 等しい | 等しくない |
| 遅延呼び出しの中の `runtime.Caller` が答える行 | `return` の行 | 関数の終わりの行 |
| `reflect.TypeOf(json.RawMessage{})` と、`json.RawMessage` のフィールドの型の比較 | 同じ | 違う |

ほかに、次のものが動くようになった。

- パッケージ変数の初期化の順序。同じ名前のメソッドやフィールドがあるだけで、関係のない変数を先に初期化しようとして順序が崩れることがあった（chroma、gval）。
- `sync/atomic` の `Value` と `Pointer[T]` のフィールドを reflect で読むこと。

## 20. 13 回目の 10 ライブラリの結果

終わりの条件を 13 度目に測った。最初の実行での一致は 1,726 件中 915 件（53.0%）で、90% には届かない。一致しなかった 811 件のうち 734 件は RoaringBitmap で、アセンブリの関数を 1 つ呼べないために、ほぼすべてのテストが始まる前に止まっていた。残りの 9 個だけで数えると 989 件中 912 件（92.2%）になる。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| hashicorp/go-memdb v1.3.5 | 70 / 71 | 70 / 71 | `runtime/pprof` のゴルーチンのプロファイル |
| armon/go-radix v1.0.0 | 7 / 7 | 7 / 7 | |
| muesli/reflow v0.3.0 | 33 / 33 | 33 / 33 | |
| lucasb-eyer/go-colorful v1.5.0 | 70 / 116 | 70 / 116 | 色空間を走査するテストが時間切れになる |
| tdewolff/parse v2.25.0 | 107 / 125 | 109 / 125 | `TestVariableLookup` と `TestParseFloatRandom` が終わらず、後の件が時間切れになる |
| segmentio/ksuid v1.0.4 | 30 / 30 | 30 / 30 | |
| creasty/defaults v1.11.1 | 142 / 150 | 150 / 150 | |
| sahilm/fuzzy v0.1.3 | 5 / 5 | 5 / 5 | |
| expr-lang/expr v1.18.2 | 448 / 452 | 448 / 452 | 5 万段を超える入れ子（2 件）、`TestGenerated` の時間切れ、`reflect.Value` の中身を `unsafe` で書き換えるテスト |
| RoaringBitmap/roaring v2.37.0 | 3 / 737 | 18 / 737 | 最初のほうの重いテストで時間切れになる |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 修正後の合計は、10 個を同時に測って 1,726 件中 939 件（54.4%）。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。expr には時間の制限を持つテスト（`TestExpr_timeout`）があり、同時に測ると 1 件減る。表は減る前の値。
- 時間のかかるテストを除いて測ると、1,649 件中 1,048 件（63.6%）が一致する。除いたのは、roaring で `go test` でも 0.1 秒以上かかるもの、go-colorful の 3 件、parse の 3 件、expr の `TestGenerated`。parse は 122 件すべてが一致する。
- roaring は、1 パッケージに数百のテストがあるので、制限時間の中で始まりもしないものが多い。そこで `BitSliceIndexing` を除く 2 つのパッケージのテストを、1 件ずつ 5 秒から 12 秒の制限で実行した。約 8 割が通り、残りは 1 件（`Freeze` がない）を除いてすべて時間切れで、違う答えは見つからなかった。

違う答えを返していたもの、止まっていたものは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `fmt.Printf("%T", &e.Offset)`（`e` は `*json.SyntaxError`） | `*int64` | `unsafe.Pointer` |
| `var p *int64; p = &e.Offset` | 動く | 止まる |
| `type C complex128` のゼロ値に対する `reflect.Value.IsZero` | `true` | `false` |
| 無名の構造体に埋め込みから来たメソッドの `runtime.FuncForPC` | 名前を返す | `nil` |
| 関数の中の `type P *P` で、`P` の変数に `*P` を reflect で代入する | 動く | パニックする |

ほかに、次のものが動くようになった。

- アセンブリを持つパッケージのうち、`purego` ではなく `noasm` や `appengine` のタグで Go の実装に切り替わるもの。タグは、`purego` を付けてもアセンブリが残るパッケージにだけ付ける。
- `golang.org/x/sys/cpu` と `klauspost/cpuid` が読むプロセッサの情報。拡張命令を何も持たないプロセッサとして答えるので、利用側は Go の実装を選ぶ。

## 21. 14 回目の 10 ライブラリの結果

終わりの条件を 14 度目に測った。最初の実行での一致は 1,086 件中 1,018 件（93.7%）で、初めて 90% を超えた。

| ライブラリ | 最初の一致 | 修正後 / 件数 | 残る原因 |
|---|---|---|---|
| kballard/go-shellquote（95032a82） | 4 / 4 | 4 / 4 | |
| adrg/strutil v0.3.1 | 20 / 20 | 20 / 20 | |
| peterbourgon/ff v3.4.0 | 15 / 15 | 15 / 15 | |
| stoewer/go-strcase v1.4.0 | 8 / 8 | 8 / 8 | |
| wk8/go-ordered-map v2.1.8 | 20 / 20 | 20 / 20 | |
| google/cel-go v0.30.0 | 804 / 867 | 865 / 867 | 5 秒の制限を持つ `TestConcurrentEval`、実行ごとに変わるテスト名 |
| tdewolff/minify v2.25.0 | 80 / 83 | 80 / 83 | 外部コマンドの起動（`exec.Cmd`） |
| agnivade/levenshtein v1.2.2 | 3 / 3 | 3 / 3 | |
| tidwall/match v1.2.3 | 9 / 10 | 9 / 10 | `TestMaxDepth` が終わらない（`go test` でも 0.7 秒） |
| go-playground/form v4.5.2 | 55 / 56 | 55 / 56 | 10〜500 ミリ秒の制限を持つ `TestNestedArrayPerformance` |

- 10 個は、この文書とテストに名前が出てこないものから、測る前に選んで固定した。
- 測ったのは、13 回目の修正を含み、14 回目の修正を含まない版。1 パッケージの制限時間は、最初の実行が 100 秒、修正後が 170 秒。
- match と form は、ほかと同時に測ると `go test` のほうが時間の制限で失敗するので、単独で、60 秒の制限で測った。
- cel-go は件数の 8 割を占める。cel-go を除いた 9 個だけで数えると、最初の一致は 219 件中 214 件（97.7%）になる。
- 修正後の合計は 1,086 件中 1,079 件（99.4%）。残る 7 件に、minigo が違う答えを返しているものはない。`protobuf` はメッセージの文字列表現の空白をビルドごとに変えるので、それを名前に含むテストは名前が合わない。

違う答えを返していたもの、止まっていたものは次のとおり。どれも main にあった誤り。

| 再現 | Go | minigo |
|---|---|---|
| `type F float64; F(uint64(1<<63))` | 9.2e18 | -9.2e18 |
| `type A = I; v := x.(A); v == nil`（`x` は nil ポインタを持つインターフェース） | `false` | `true` |
| `struct{ time.Duration }` の値の `Seconds()` や `String()` | 動く | 止まる |
| `*(*unsafe.Pointer)(p)` で map、インターフェース、nil ポインタのフィールドを読む | 動く | 止まる |
| `*(*[]pointer)(p)` で `[]*T` を、`*(*[]int32)(p)` で `[]Enum` を読み書きする | 動く | 止まる |
| `reflect.NewAt(t, nil)` | nil ポインタ | 止まる |

2 行目までは、間違いに気づけない種類の違いだった。3 行目は `time.Duration`、`time.Month`、`syscall.Errno` のような、標準ライブラリの名前つきの数の型すべてで起きていた。4 行目から後は、`protobuf` が `proto.Marshal` と `proto.Unmarshal` の中で使っている。
