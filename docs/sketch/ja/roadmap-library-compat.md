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
5. `minigo inspect` と合わせて v0.3.0 を出す。

gjson、logrus、go-cmp は `unsafe` や `x/sys/unix` の扱いを決める必要がある。3 と 4 とは別に、選択肢を比べてから進める。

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
