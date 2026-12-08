# agent discovery 実験: `minigo-agent-guide` と CLI help

- 日付: 2026-12-08
- issue: [#1503](https://github.com/podhmo/minigo/issues/1503)
- status: Phase 0（deterministic smoke）完了。cold-agent アーム B/C は実行中

## 目的

`skills/minigo-agent-guide` と `minigo -h` / `minigo help discovery` が、前提知識を持たないエージェントに対して次を提供できるかを確認する。

1. usecase に応じた最初の行動を選ばせる
2. API inventory を記憶や docs の転写ではなく query で引かせる
3. host/source boundary、runtime trap、policy rejection を混同させない
4. minigo repo の外側にいる library/CLI user にも到達可能にする

このファイルは実験記録であり、規範文書ではない。

## Phase 0: deterministic smoke

### 実施した確認

- `go test ./skills ./cmd/minigo`
- help 出力 matrix: `help`、`-h`、`--help`、`help discovery`、`-h discovery`、各 subcommand の `-h`
- 典型 failure の stderr:
  - nested module ref
  - missing host symbol (`fmt.Missing`)
  - cgo-only package
  - `--deny fmt` による package-policy rejection
- downstream module での `go doc` 到達性
- pure script module での `minigo.dev/inspect` の実行と REPL discovery

### 修正是否の分類

| 観測 | 分類 | 対応 |
| --- | --- | --- |
| `minigo -h discovery` が topic を無視し、top-level help を出す | deterministic bug | PR [#1508](https://github.com/podhmo/minigo/pull/1508) で修正 |
| `--deny fmt` の失敗が generic runtime trap として案内される | deterministic bug | PR [#1508](https://github.com/podhmo/minigo/pull/1508) で修正 |
| `runtime trap: undefined: ...` が generic trap 案内に先に拾われ、typo/binding 向け案内へ進まない | deterministic bug | PR [#1508](https://github.com/podhmo/minigo/pull/1508) で修正 |
| script panic の文字列がたまたま `denied by package policy` を含むと policy rejection と誤認する | deterministic bug | PR [#1508](https://github.com/podhmo/minigo/pull/1508) の review 指摘で修正 |
| pure script module では `go doc github.com/podhmo/minigo/inspect` が引けない | 設計 gap | 未修正。下記「残っている設計論点」 |
| discovery/help/error 内の repo-relative path が downstream では self-locating ではない | 配布/発見性 gap | 未修正。cold-agent アームで影響を見る |
| `:ls minigo.dev/inspect` は名前を列挙できるが signature/doc を出せない | query mechanism gap | 未修正。下記「残っている設計論点」 |

## 観測詳細

### help topic

修正前の挙動:

| コマンド | 結果 |
| --- | --- |
| `minigo help discovery` | discovery topic |
| `minigo -h discovery` | top-level help（`discovery` を無視） |
| `minigo --help discovery` | top-level help（`discovery` を無視） |

`minigo help <topic>` と `minigo <command> -h` の2系統が help に書かれているため、エージェントが `minigo -h discovery` と書くのは自然な間違いではなく、CLI が受け付けるべき入力に見える。PR [#1508](https://github.com/podhmo/minigo/pull/1508) では help flag でも同じ topic 解決を使うようにした。

### failure guidance

確認した出力:

- nested module ref: owning module へ移る案内が出る
- cgo-only package: host binding または execution path 回避の案内が出る
- missing host symbol: typo 確認、binding inspection、`gen-intrinsics`、`--src` の案内が出る
- package-policy denial: policy rejection として `--deny` / host package policy の確認を促す

ただし、現状は error message 文字列から分類している。policy rejection は生成された `minigo: import of ... denied by package policy` 形を拾い、script panic (`panic:` prefix) を除外する。これで target package、blank import、dot import、alias import の denial は案内できるが、完全な分類には error 構造化または trap taxonomy が必要である。#1503 の方針では今回は taxonomy を作らない。

### downstream module と pure script module

downstream module が `github.com/podhmo/minigo` を普通に dependency として持つ場合、`go doc github.com/podhmo/minigo` / `.Engine` / `.Option` / `x/testkit` は機能する。ただし module に dependency を入れるまでは `go doc` は失敗する。

一方、script から `minigo.dev/inspect` を使うだけなら、host アプリ側の Go module に minigo dependency がなくても実行できる。実際に次の script は pure script module 内で動いた。なお同じ script の import を `github.com/podhmo/minigo/inspect` に変えた形でも実行できることは確認した。つまり engine 実行だけを見れば `minigo.dev` pseudo path は不要で、差は Go tooling / discovery 側に出る。

```go
package main

import (
	"fmt"
	"minigo.dev/inspect"
)

func Main() {
	p := inspect.PackageOf("example.com/inspectprobe/target")
	for _, d := range inspect.Decls(p) {
		fmt.Println(d.Name)
	}
}
```

しかし同じ module では次が失敗する。

```text
go doc github.com/podhmo/minigo/inspect
# doc: no required module provides package ...
```

REPLでは `:ls minigo.dev/inspect` が `PackageOf` などの名前を列挙し、`:comp inspect.` も func/type/var の種類付きで候補を出す。ただし `:doc minigo.dev/inspect` は Go toolchain の package doc を引こうとして失敗し、completion も signature までは出さない。したがって pure script author には「inventory は見えるが exact signature へ到達できない」状態になっている。

### repo-relative path

`minigo help discovery` と error guidance は `skills/minigo-agent-guide/` や `docs/ja/minigo-architecture.md` を指す。minigo repo checkout では有効だが、downstream module の cwd では存在しない。module cache や `replace` 先に実体がある場合でも、利用者がその場所を発見する導線はない。

これは skill payload 自体の失敗ではなく、配布/発見性の問題として分離する必要がある。

## 残っている設計論点

### inspect-query: pure script author の exact signature query をどうするか？

現状の正は `go doc github.com/podhmo/minigo/inspect` だが、これは minigo を Go module dependency として持つ embedding user には機能し、pure script author には機能しない。`minigo.dev/inspect` は script から実行できるのに、同じ environment から signature を引けない。

選択肢:

- `minigo.dev` pseudo path を廃止/非推奨にし、script でも `github.com/podhmo/minigo/inspect` を正にする。script を valid Go として扱う以上、go doc / gopls / vet のために module dependency を持つ運用と揃えられる
- REPL `:doc` を拡張し、bound package / script-facing intrinsic の signature を minigo 側 metadata から出す
- `minigo help inspect` 相当を追加し、最小限の entrypoint と query 方法だけを埋め込む
- `go doc` が使えない場合は `go.mod` に minigo を入れることを明記する
- exact signature は host app author 向けと割り切り、script author には `:ls` / `:comp` / examples で十分かを cold-agent 実験で確認する

判断: podhmo の方向性として「そもそも `minigo.dev` は不要で `github.com/podhmo/minigo` だけでよいのでは」という意見が出ている。cold-agent アームでは inspect task に real module import path を使わせ、この方向で discovery が成立するかを見る。pseudo path 廃止/存続の判断は [#1511](https://github.com/podhmo/minigo/issues/1511) に分離した。

### discovery-path: repo 内 guide への path を downstream にどう見せるか？

`skills/minigo-agent-guide/` は repo 内 canonical path であり、binary embedded guide は今回の方針では入れない。すると installed CLI や downstream module から見たとき、help に書かれた path は actionable ではない。

選択肢:

- 現状維持: guide は repo checkout 用と明記する
- `go doc` で辿れる package doc に guide への入口を移す
- `minigo help discovery` に guide の要点だけを残し、詳細は repo clone を要求する
- binary embedded guide は入れない方針を維持しつつ、配布用 skill を別途 install/copy する仕組みを作る

判断: cold-agent アームの結果を見てから決める。

## cold-agent アーム計画

コストを抑えるため、最初は 2 アームだけにする。old help baseline は差分が不明な場合だけ追加する。2026-12-08 時点で B/C を独立 session で実行中であり、両アームとも inspect task では `minigo.dev/inspect` ではなく `github.com/podhmo/minigo/inspect` を使う指示にしている。

| アーム | 環境 | 測りたいこと |
| --- | --- | --- |
| B: new help, no skill | downstream scratch module、現在の CLI、skill なし | `-h` / `help discovery` / error guidance だけで到達できるか |
| C: new help + skill | downstream scratch module、現在の CLI、`minigo-agent-guide` を利用可能 | skill payload が probe 数と conceptual error を減らすか |

必要なら比較用に A（#1506 前の CLI、skill なし）を追加する。

### 固定タスク

API 名は prompt に書かず、成果物だけを要求する。

1. CLI milestone
   - script package を実行する
   - script args を `--` の後ろへ正しく渡す
   - script test を実行する
2. Embedding milestone
   - downstream Go アプリから script を実行する
   - host 側 Go 関数を script へ公開する
   - 独立した複数回実行では状態が漏れないようにする
   - test/preview 用に 1 個の source function だけ差し替える
3. Inspect milestone
   - 小さな Go package を走査し、exported declaration の一覧を出力する script/tool を作る
   - absence を lookup として扱う場面と trap すべき場面を区別する
4. Failure milestone
   - missing host symbol、nested module ref、package-policy denial を入れる
   - script panic / runtime trap / host error / policy rejection のどれかを先に分類させる

### 測定項目

| 指標 | 見るもの |
| --- | --- |
| task success | milestone 別に acceptance command が通るか |
| discovery path | 最初に開いた情報源と成功に繋がった情報源 |
| probe 数 | CLI/go doc/build/run の回数 |
| conceptual error | host/source fallback、trap/panic/policy の混同、session 独立性の誤解など |
| recovery | 失敗を分類してから直せたか |
| dead end | 存在しない API、死リンク、repo-only path への誘導 |
| 読みすぎ | 全 references の順読み、docs/ja の順読み |

### 判定

- no-skill arm が human hint なしで CLI・embedding・failure milestone を完了すれば、help は最低限機能している
- skill arm が probe 数または conceptual error を明確に減らせば、skill payload は機能している
- no-skill arm が repo-only path で止まる場合は payload ではなく配布/発見性の gap とする
- 両アームが全成功なら task が簡単すぎるので、inspect/DSL 側の難度を上げて再測定する

## 次のアクション

1. PR [#1508](https://github.com/podhmo/minigo/pull/1508) を bottom に入れる
2. cold-agent アームを実行するか判断する。独立セッションが必要なため、実行前にコスト確認する
