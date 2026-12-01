# gom sandbox 探索コードによる minigo 処理系バグ洗い出し

2026-12-01。`podhmo/gom` の [sandbox-attempts](https://github.com/podhmo/gom/blob/main/docs/ja/sandbox-attempts.md) に挙がっている探索コードを Go に移植し、Go ツールチェーンを oracle として minigo と出力を比較した。目的は gom 自体の評価ではなく、「実用的な小さい CLI / HTTP / JSON / 並行処理のプログラムが minigo でそのまま動くか」を調べることだった。

## 方法

- ハーネス: `tools/gomsandbox`
- ケース: `testdata/gomsandbox/cases`
- 実行: `go run ./tools/gomsandbox`
- 判定: 各ケースを `go build` した oracle と `minigo run` で同じ引数・標準入力・一時ファイルで実行し、exit status / stdout / stderr を比較する
- network / random / time / command execution を含むものは、決定的な `-selftest` または性質チェックに寄せた

移植は gom コードの機械的な写しではなく、同じ振る舞いを持つ Go 版の behavior port である。gom の sum type や `Result` は Go では struct / error に置き換えた。`shop/` だけはサブパッケージ import を試すため `domain/` パッケージに分けた。

## 対象

run 1:

- tools: `wcl`, `b64`, `pick`, `jqp`, `jot`, `s256`, `duu`, `hs`, `calc`, `srv`, `runner`, `tpl`
- probes: JSON marshal/unmarshal, `flag`, regexp, `select`+ticker, `Stringer`, shared reference, generics, `http.HandlerFunc`, `filepath.WalkDir`, `slices.Sort`, blank `embed` import

run 2:

- tools: `csvcut`, `until`, `pscan`, `freq`, `rmv`, `tabl`, `passgen`, `jsonl2csv`, `shop/`
- recheck probes: bit ops/file flags, `//go:embed`, nil pointer, JSON tags, methods, partial application 相当, `slices.SortFunc`

合計 40 ケース。

## 結果

`template.ParseFiles` の binding を追加した後の sweep では **37/40 PASS, 3/40 TRAP** だった。

| case | 結果 | 観測 |
| --- | --- | --- |
| `jqp` | TRAP | nested `json.RawMessage` を再度 `json.Unmarshal` すると `unexpected end of JSON input` |
| `hs` | TRAP | `net/http/httptest` 経由のサーバ起動で `cannot take address of http2server` |
| `probe-handler` | TRAP | `http.HandlerFunc(handler)` を使うサーバ起動で同じく `cannot take address of http2server` |
| その他 37 case | PASS | oracle と exit status/stdout/stderr が一致 |

初期 sweep では `tpl` も `undefined: template.ParseFiles` で失敗したが、これは `text/template.ParseFiles` / `html/template.ParseFiles` を bind する修正で解消し、`template_parsefiles` regression case を追加した。

PASS した範囲には、stdin/stdout、CSV、JSONL→CSV、regexp rename、ファイル walk、sha256、base64、generics、method/Stringer、shared pointer、select+ticker、`os/exec`、TCP port scan、`net/http` client/server、`embed`、モジュール内サブパッケージ import が含まれる。特に `srv` や `pscan` が通る一方で `hs`/`probe-handler` が落ちるので、HTTP 関連は「すべて動かない」のではなく初期化・型適配の経路依存になっている。

## 残っているバグ

### 1. nested `json.RawMessage` が host box のまま残る

最小化した流れ:

```go
var m map[string]json.RawMessage
_ = json.Unmarshal([]byte(`{"users":[{"name":"alice"}]}`), &m)
cur := m["users"]
var xs []json.RawMessage
_ = json.Unmarshal(cur, &xs)
```

go では `cur` は配列 JSON の bytes として次の decode に使える。minigo では map から取り出した値が host box 参照っぽく残り、`len(cur)` は `len of *runtime.GoValue`、nested decode は `unexpected end of JSON input` になる。`json.RawMessage` は `encoding/json` だけでなく JSON wrapper/rewriter 系ツールの中核なので、release blocker 候補として TODO.md に登録した。

### 2. source-interpreted `net/http` のサーバ初期化が `http2server` で落ちる

`hs` と `probe-handler` はどちらも `net/http` server 側で次の trap になる:

```text
minigo: runtime trap: cannot take address of http2server
File "/usr/local/go/src/net/http/server.go", line 3657, in Server.protocols()
```

`http2server` は `internal/godebug.New("http2server")` の返り値で、`Server.protocols()` から `http2server.Value()` を呼ぶ経路で落ちる。`internal/godebug` 単体や単純な `sync.Once.Do` では再現しなかったため、net/http source interpretation、package var の型推論、host-bound `internal/godebug`、callback 境界の組合せを切り分ける必要がある。

`srv` は PASS する一方、`http.HandlerFunc(handler)` を使う `probe-handler` は fail する。`httptest` も同じ下層で fail するので、HTTP サーバ系は統合テストを増やして入口ごとの差を pin する必要がある。

## TODO への反映

- nested `json.RawMessage` の host box 残存を修正する entry を `TODO.md` の v0.1.0 blockers に追加した
- `net/http` server 初期化の `http2server` trap を修正する entry を同じく追加した

`template.ParseFiles` はこの stack 内で修正済みなので TODO には残さない。

## 補足

この harness は go oracle との差分を見るもので、gom の後方互換テストではない。今後 gom 側の sandbox が増えた場合も、同じ粒度で `testdata/gomsandbox/cases` に behavior port を足せる。minigo 側の差分を小さく pin したい場合は、該当箇所を `testdata/difffuzz` に移すか、残存 bug 修正時に minimized case を追加する。
