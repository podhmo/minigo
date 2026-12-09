# selfish を minigo で動かす実験

2026-12-09。`podhmo/selfish` を minigo 上で実行し、実用 CLI がどこまで動くかを確認した。あわせて、機能の不足だけでなく、`minigo help`・`go doc`・REPL・ガイドから辿れる情報と、コードを読まないと分からない情報を分けて記録する。

対象:

- minigo: この checkout (`main`) + 本実験中の修正
- selfish: `~/ghq/github.com/podhmo/selfish` の `main` + 本実験中の迂回修正
- 実行形態: 外部 API を呼ばない dry-run 相当。`--client fake --silent` を使い、gist は実際には作成しない

## 結論

**修正後は、selfish の fake-client dry-run が minigo 上で compiled Go と同じ出力・同じ終了コードで動いた。**

比較したのは次の 5 系統である。

| 系統 | 結果 |
|---|---|
| `--client fake --silent _examples/Makefile` | exit code と出力が一致 |
| 環境変数 `CLIENT=fake SILENT=true` | exit code と出力が一致 |
| positional arg の後に flag (`_examples/Makefile --client fake --silent`) | exit code と出力が一致 |
| 環境変数 `CLIENT=github` を CLI `--client fake` が上書き | exit code と出力が一致 |
| `--help` | exit code と出力が一致 |

比較では log timestamp と実行 binary 名だけを正規化した。request body、保存先 path、directory ignore の message、`create success. (id="")` まで一致した。

ただしこれは **fake transport を通る限定的な成功**である。実際の GitHub API への network I/O、認証、browser を開く経路は試していない。また fake transport でも `net/http` の request 構築など source-interpreted stdlib の一部は通っているので、この経路では意味のある確認にはなっている。

## 再現コマンド

```sh
# compiled Go の oracle。実 API には出ない
cd ~/ghq/github.com/podhmo/selfish
go run . --client fake --silent _examples/*

# minigo。script 引数は `--` の後に置く
# 実験時は current source から build した binary を使った
cd ~/ghq/github.com/podhmo/minigo
go build -o /tmp/minigo-dev ./cmd/minigo
cd ~/ghq/github.com/podhmo/selfish
/tmp/minigo-dev run . -- --client fake --silent _examples/*
```

注意: selfish は fake client でも commit history と config directory には触れる。実験でも `~/.config/selfish/selfish.history` への保存処理までは実行された。

## 観測した blocker と対応

### 1. flagstruct の unsafe reflection

最初の失敗:

```text
runtime trap: cannot convert int to *string
at github.com/podhmo/flagstruct/flagstruct.go in (*Binder).walkField()
```

`flagstruct` は struct field に対して `reflect.Value.UnsafeAddr()` を取り、`unsafe.Pointer` 経由で `*string` などに変換している。minigo の README は `unsafe.Pointer` reinterpretation を unsupported と明記しているので、これは処理系の boundary に近い。

今回は minigo 側で unsafe reinterpretation を実装しようとはせず、selfish 側を迂回した。

- `github.com/podhmo/flagstruct` を外す
- `github.com/spf13/pflag` で `--alias` / `--delete` / `--secret` / `--silent` / `--client` / `--debug` を直接登録する
- `ENV_PREFIX` 付きの環境変数 fallback を `setFlagsFromEnv` として再実装する
- CLI で明示された flag は環境変数で上書きしない挙動を保つ

### 2. os/user.Current 経由の OS 内部

flag 処理を迂回すると次に進んだ。

```text
runtime trap: undefined: syscall.ELOOP
at os/user ...
at selfish/pkg/commithistory.DefaultConfigDir()
```

`os/user.Current()` は source interpretation では OS 固有の内部実装に落ちる。selfish が必要としているのは home directory だけなので、selfish 側を `os.UserHomeDir()` に変えた。こちらは minigo に host binding がある。

`os/user.Current()` 自体は未対応のままなので、TODO.md に残課題として記録した。

### 3. time.Until 不足

さらに進むと、`net/http` client 内部から次の trap になった。

```text
runtime trap: undefined: time.Until
```

`--src time` は一見すると迂回策だが、`time.runtimeNano` のような bodiless declaration に進むだけで逆効果だった。

```text
runtime trap: no implementation for bodiless decl time.runtimeNano
```

これは host binding 側の単純な欠けなので、minigo に `time.Until` binding を追加した。regression case は `testdata/difffuzz/time_until`。

### 4. encoding/json の omitempty

`time.Until` を直した後、fake transport 経由の create は最後まで実行できたが、compiled Go と比べると request body が違った。

```diff
-{"description":"","public":true,"files":{...}}
+{"public":true,"files":{...}}
```

原因は `omitempty` の empty 判定が runtime shape だけを見ていたこと。Go の `encoding/json` は pointer/interface について「nil か」だけを見る。non-nil pointer が指す空文字列や、non-nil interface に入った空文字列は empty ではない。minigo 側を修正し、regression case は `testdata/difffuzz/json_omitempty_ptr`。

これは trap ではなく silent divergence なので、今回の中では特に重要なバグだった。

### 5. sort.StringSlice 不足

selfish 側の env fallback は `pflag.(*FlagSet).VisitAll` を使う。その内部で `sort.StringSlice` が必要になり、次の trap になった。

```text
runtime trap: undefined: sort.StringSlice
```

`sort.Strings` などの関数は host binding にあったが、named slice type 自体が package scope に登録されていなかった。host-named-slice を扱う仕組み (`HostType`, `HostSliceBoundary`) は既にあったので、`sort.StringSlice`・`sort.IntSlice`・`sort.Float64Slice` を公開した。regression case は `testdata/difffuzz/sort_stringslice`。

### 6. os.LookupEnv 不足

env fallback の再実装は `os.LookupEnv` を使う。minigo には `os.Getenv` / `os.Setenv` などはあったが `os.LookupEnv` だけがなかった。

```text
runtime trap: undefined: os.LookupEnv
```

2 値返しの host binding を追加した。regression case は `testdata/difffuzz/os_lookupenv`。

### 7. go.mod の single-line require + comment

`go mod tidy` 後に急所らしき場所で新しい trap が出た。

```text
runtime trap: import github.com/google/go-querystring/query:
import path "github.com/google/go-querystring/query" could not be resolved
```

一見すると module cache や dependency 解決全体の失敗に見えるが、実際には go.mod の形に依存していた。

```go.mod
require github.com/google/go-querystring v1.1.0 // indirect
```

minigo の locator は single-line `require` をちょうど 3 field の行だけとして読んでいた。末尾に `// indirect` があると field 数が増え、require が無視されていた。block 形式なら読めていたため、`go mod tidy` 前は偶然通っていた。

`require <path> <version>` の後ろに comment があってもよいように修正し、`pkg/locator` に unit test を追加した。これは selfish ではなく minigo 側の実バグだった。

## 最終的に変更したもの

### selfish 側

- `flagstruct` をやめ、`pflag` 直接登録 + env fallback を自前実装に変更
- `os/user.Current()` を `os.UserHomeDir()` に変更
- `go mod tidy` 実施

selfish 側の `make test` は通った。

### minigo 側

- `time.Until` binding 追加
- `encoding/json` の `omitempty` 判定修正
- `sort.StringSlice` / `sort.IntSlice` / `sort.Float64Slice` type binding 追加
- `os.LookupEnv` binding 追加
- go.mod locator が single-line require の trailing comment を読めるように修正
- regression cases 追加:
  - `testdata/difffuzz/time_until`
  - `testdata/difffuzz/json_omitempty_ptr`
  - `testdata/difffuzz/sort_stringslice`
  - `testdata/difffuzz/os_lookupenv`
- 残課題を TODO.md に追加:
  - source-interpreted `os/user` の syscall/platform surface
  - host-binding inventory と package-mode guidance の discoverability 改善

### 検証

minigo 側で次を実行し、全部通った。

```sh
make format
make lint
make test
```

## 機能面の残り制限

- `flagstruct` のような `unsafe.Pointer` reinterpretation 依存コードは今回の修正では動かない。boundary として README には既に書かれている
- `os/user.Current()` は依然として source-interpreted OS internals に落ちる
- real network を伴う `net/http` の end-to-end は未確認。fake transport での request 構築と client 呼び出しは通るが、実際の network round trip は別問題
- browser open 経路、認証済み GitHub client、実 API 応答の decode は未確認
- 今回の成功は selfish の主要な fake dry-run 経路に対するもので、go-github の全機能が動くことを意味しない

## 追記: 実アップロードの確認

このレポート自体を secret gist としてアップロードも試した。`--alias` を使う selfish の実通信経路では、flag 周りの修正後も次の trap まで進んだが、実 HTTP 通信には到達できなかった。

```text
runtime trap: cannot convert *http.Header to *http2.Header
```

これは source-interpreted `net/http` が HTTP/2 初期化に進む境界である。仮に HTTP/2 を無効化しても、`crypto/tls` 以下は host binding されていないため、現状の real HTTPS upload は architectural boundary と判断した。

なお、実通信の前に出た `cannot use boolValue as bool` / `cannot use stringValue as string` は、selfish 側の不正ではなく minigo 側の correctness bug と判断した。`pflag` の内部では `type boolValue bool` のような named scalar type へ valid Go の pointer conversion をしている。cross-package conversion と embedded pointer field read が組み合わさると、minigo が destination field の declared type ではなく foreign named scalar type を保持してしまう。最小 repro は issue に記録した: https://github.com/podhmo/minigo/issues/1522 。一時的に selfish 側の custom `flag.Value` adapter も試したが、これは root-cause fix ではなく workaround なので取りやめ、通常の `pflag` registration を repro として残す方針に戻した。

一方、レポートのアップロード自体は、minigo script から `os/exec` 経由で `gh gist create` を呼ぶ迂回で成功した。`gh` では secret が default なので `--secret` は使っていない。

```text
✓ Created secret gist experiment-selfish.md
https://gist.github.com/podhmo/43715e6b9c0fb0dd16b9d014ef60738d
```

つまり、minigo 経由で外部コマンドを使った gist upload は成功したが、selfish の `net/http` 実装経由での upload は未成功である。selfish 本体は custom flag adapter を入れない通常の `pflag` 実装に戻している。issue #1522 は https://github.com/podhmo/minigo/pull/1523 で修正され、この修正と本実験の stdlib binding 修正を合わせた binary では、通常の `pflag` のまま `--alias` / bool flag を使う fake-client 経路が通ることを確認した。real HTTPS の boundary は残る。

## 情報の発見性

### 分類表

| 知りたかった事実 | help / go doc / REPL / guide から辿れるか | 実際にどう発見したか | 評価 |
|---|---|---|---|
| script 引数は `--` の後に置く | `minigo help run` で分かる | help を読んだ | 充足 |
| `--src` で source interpretation を試せる | `minigo help run` で分かる | help を読んだ | 充足 |
| runtime trap が unsupported/unresolved path への到達である | trap 後の next step に出る | 実際の trap を読んだ | 充足 |
| missing host member には Bind / gen-intrinsics / `--src` が候補 | trap 後の next step に出る | 実際の trapを読んだ | 概ね充足。ただし stdlib binding の場合、CLI user には upstream 修正が必要なことが多く、案内はやけに汎用的 |
| どの package が host-bound か | help では分からない。REPL `:ls` や `:bindings` で個別には見える | `internal/stdlib/...` と `stdlibreg.go` を読んだ | 不十分。package 一覧や mode 対応表が静的に欲しい |
| `time.Until` や `os.LookupEnv` が binding 済みか | REPL `:ls time` / `:ls os` で個別確認できる | 実装を読み、その後 REPL でも確認した | 部分的に充足。欠けた symbol を知っているときは確認できるが、全体 inventory はない |
| `--src time` が bodiless declaration に落ちる | help からは分からない | 実行し、`time` の stdlib source を読んだ | 不十分。どの package で `--src` が有効/無効かの指針がない |
| `unsafe.Pointer` reinterpretation が unsupported | README にはある | README + flagstruct の実装 + traceback を突き合わせた | 部分的に充足。原則は書いてあるが、trap `cannot convert int to *string` だけでは原因に辿り着きにくい |
| minigo の `reflect` facade が real address を返さない | help からは分からない | `minireflect` の実装を読んだ | 不十分。reflect/unsafe boundary の専用 reference が欲しい |
| `encoding/json` の struct/tag/omitempty 対応範囲 | help からは分からない | `internal/stdlib/json` の実装と diff oracle を読んだ | 不十分。stdlib package ごとの fidelity 方針が見えない |
| `net` は host-bound だが `net/http` は source interpretation 寄り | help からは分からない。REPL で個別には推測できる | 実装と既存 sketch (`exploration-gom-sandbox.md`) を読んだ | 不十分。HTTP が「どこまで host / どこから source」かは利用者にとって重要 |
| `sort.StringSlice` のような named slice type の公開方法 | embedding API の `go doc` だけでは分からない | `HostType`・`HostSliceBoundary`・net.IP の例・`TestHostBoxedNamed` を読んだ | 不十分。拡張者向けの guide 知識になっていない |
| external module が lazy に source interpretation される | trap 後の案内や guide の断片から推測できる | traceback と resolver 実装を読んだ | 部分的に充足。依存内部で failing frame が出ることは分かるが、解決順序は見えにくい |
| go.mod の single-line `require ... // indirect` が読めなかった | help からは分からない | `go mod tidy` 前後の差と `pkg/locator` の parser を読んだ | 不十分。module resolution error は「not resolved」としか言わず、go.mod parse shape の疑いに届かない |

### 良かった点

- `minigo help run` の引数規則は正確で、最初の実行形態は迷わなかった
- trap に続く next step は、trap を silent bug と区別する思考を促す点で有用だった
- `minigo help discovery` が `go doc` / REPL / guide の使い分けを明示しているのはよい
- REPL `:ls` は「この package にこの symbol はあるか」を確かめる手段として実際に使えた

### 不足していた点

- help/discovery は API inventory を「query せよ」と言うが、query 対象が package 単位で、query する package名を知らない場合の入口が弱い
- `--src` は強力だが、stdlib のどの package で bodiless decl に落ちるかは利用者には見えない
- trap guidance は `Bind` / `gen-intrinsics` を勧めるが、stdlib binding の欠けを end user が直す場面と upstream を直す場面の区別が弱い
- silent correctness bug (`omitempty`) は help では絶対に見つからない。compiled Go oracle との byte-level diff が必要だった
- host binding inventory、package mode、fidelity matrix が一箇所にない

## 所感

selfish 程度の CLI でも、minigo 上では「stdlib binding の small gap」「依存ライブラリの unsafe 境界」「go.mod parser の細かな不整合」が連鎖して現れた。一方で、これらを潰した後は fake-client dry-run が compiled Go と一致するところまで到達した。

機能面では、今回直した小さな binding gap は実用アプリを動かす上で効果が大きい。情報面では、README と help が大原則を教えてくれる一方、個別 stdlib package が host/source どちらでどこまで動くかは依然として実装知識に依存している。実用 CLI の移植調査では、この discoverability の不足が機能不足そのものと同じくらい時間を消費する。
