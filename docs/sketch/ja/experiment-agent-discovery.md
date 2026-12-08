# agent discovery 実験: `minigo-agent-guide` と CLI help

- 日付: 2026-12-08
- issue: [#1503](https://github.com/podhmo/minigo/issues/1503)
- status: Phase 0（deterministic smoke）と最小 cold-agent アーム B/C が完了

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

判断: pseudo path は最終状態として残さないことが 2026-12-08 の PR [#1509](https://github.com/podhmo/minigo/pull/1509) review で決まった。cold-agent アームでは inspect task に real module import path を使わせ、この方向で discovery が成立することを確認した。dependency/migration の contract は [#1511](https://github.com/podhmo/minigo/issues/1511) で詰める。

### discovery-path: repo 内 guide への path を downstream にどう見せるか？

`skills/minigo-agent-guide/` は repo 内 canonical path であり、binary embedded guide は今回の方針では入れない。すると installed CLI や downstream module から見たとき、help に書かれた path は actionable ではない。

選択肢:

- 現状維持: guide は repo checkout 用と明記する
- `go doc` で辿れる package doc に guide への入口を移す
- `minigo help discovery` に guide の要点だけを残し、詳細は repo clone を要求する
- binary embedded guide は入れない方針を維持しつつ、配布用 skill を別途 install/copy する仕組みを作る

判断: cold-agent アームの結果を見てから決める。

## cold-agent アーム計画

コストを抑えるため、最初は 2 アームだけにする。old help baseline は差分が不明な場合だけ追加する。2026-12-08 に B/C を独立 session で実行した。両アームとも inspect task では `minigo.dev/inspect` ではなく `github.com/podhmo/minigo/inspect` を使う指示にした。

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

## cold-agent アーム結果（2026-12-08）

### 方法と制約

実験 kit は downstream module `example.com/expwork`、fixture script、prebuilt CLI、warm module cache から作った。CLI は PR [#1508](https://github.com/podhmo/minigo/pull/1508) の `5671eedc` 時点相当で、`undefined: main.main` 向けの案内はまだ入っていない。B は skill なし、C は `skills/minigo-agent-guide` を別添えした。

重要な制約がある。child session の VM には org 環境由来の `/home/ubuntu/repos/minigo` が pre-clone され、その `AGENTS.md` が context に注入され、harness 側でも `minigo-agent-guide` skill が提示されていた。両アームとも repo/guide を開かなかったと報告しているが、routing hint 自体は見えている。したがってこれは厳密な cold-start ではなく、「downstream artifact だけを使い、repo を開かない」条件での比較である。n=1 ずつなので wall-clock や回数は参考値に留める。

また実験 kit 側の cache copy 手順に ambiguity があった。`cp -R .../download ~/go/pkg/mod/cache/download` は destination が既存だと `download/download` に入る。B はここで一度 `go doc` に失敗した。これは minigo ではなく kit の欠陥なので、製品 finding からは分ける。

### outcome

| アーム | CLI | embedding | inspect | failure | wall-clock目安 |
| --- | --- | --- | --- | --- | --- |
| B: no skill | pass | pass | pass | pass | 約3分40秒 |
| C: skillあり | pass | pass | pass | pass | 約4分40秒 |

両アーム全 milestone pass。したがって task success では差が出ず、事前の判定基準どおり「pass/fail を分けるには task が簡単すぎた」となる。ただし discovery path と残った誤解には差が見えた。

### discovery path の差

B は `minigo -h` / `minigo help <topic>` を広めに見てから、`go doc github.com/podhmo/minigo`、`go doc -all github.com/podhmo/minigo/inspect`、REPL、throwaway probe で挙動を確かめた。`NewSession` と args の関係、script 内 `recover` で trap を捕まえられないこと、lookup-style inspect の境界は実験して理解している。

C は skill の use-case router から `embedding.md`、`inspect-and-special-forms.md`、失敗分類後に `traps-and-boundaries.md` の 3/5 reference だけを読み、あとは対象 symbol への `go doc` に進んだ。全 reference や docs/ja の順読みはしなかった。この点では router は意図どおり機能した。

一方で、C のほうが wall-clock は長く、probe 数にも明確な削減は見られなかった。skill は「探す場所」を絞ったが、今回の task では `go doc` と help だけでも十分辿れた。数値上の効果を測るには、inspect/DSL など未学習 API の比重が高い、もう少し難しい task が必要である。

### 共通して残った conceptual error

両アームとも次を踏んだ。

1. `minigo run ./helloscript -- alpha beta` は default entry `main` を探し、`undefined: main.main` になる。fixture の `Main` は明示する必要がある
2. `NewSession` は independent state を作るが construction options を引き継ぐため、run ごとに異なる `WithArgs` を渡せない。異なる argv が必要なら engine を実行ごとに作る必要がある
3. `fmt.Missing` は host binding が不完全なのではなく、real Go にもない script bug。`--src fmt` は効かない

これらは skill があっても完全には防げなかった。したがって payload 側の不足として修正した。

### 見つかった gap と対応

| finding | 分類 | 対応 |
| --- | --- | --- |
| `undefined: main.main` に対する案内が typo/host binding/`--src` 側へ寄り、default entry `main` と positional Func / `--entry` を示さない | CLI guidance gap | PR [#1508](https://github.com/podhmo/minigo/pull/1508) で修正。review 指摘を受けて `mainTask` との prefix 誤判定も境界付き match に修正 |
| skill の CLI example が default entry `main` を明記していない | skill payload gap | 本 PR で `SKILL.md` に追記 |
| `NewSession` が `WithArgs` を引き継ぐこと、異なる argv には engine を分けることが skill に書かれていない | skill payload gap | 本 PR で `references/embedding.md` / `references/traps-and-boundaries.md` に追記 |
| host app test で `./script` が test package cwd から解決されて失敗する。module 内 script は import-path ref が安定 | skill payload gap | 本 PR で `references/embedding.md` に追記 |
| missing member が real Go に存在しない場合、`--src` は red herring。先に `go vet` / `go doc` で real Go の存在確認が必要 | failure guidance / skill payload gap | 本 PR で `references/traps-and-boundaries.md` に追記。CLI の短文 hint はこれ以上長くしていない |
| skill/help が参照する `examples/`、`docs/ja/`、repo-relative `skills/minigo-agent-guide/` が downstream kit からは辿れない | 配布/発見性 gap | 未修正。payload の問題ではなく packaging/discovery の問題として残る |
| `inspect.PackageOf` は missing path で tool を abort し、`LookupPackageOf` でも存在するが buildable でない dir は trap し得る。script 内 `recover` では trap を捕まえられない | semantics/docs gap | API contract としては説明可能だが、利用者には subtle。query/docs improvement の候補として残る |

### `github.com/podhmo/minigo/inspect` への寄せ

両アームとも inspect task を real module import path `github.com/podhmo/minigo/inspect` で完了した。C は contrast として `minigo.dev/inspect` でも同じく resolve することを確認した。少なくとも engine 実行と downstream module での `go doc` を両立させる観点では、real module path を正にする方向は成立する。

ただし今回の downstream module は最初から minigo dependency を持っていた。pure script module が dependency を持たない運用を許すか、valid Go tooling を優先して dependency を要求するかは migration contract として残る。pseudo path 自体は残さない方針であり、removal/migration は [#1511](https://github.com/podhmo/minigo/issues/1511) で進める。

### 判定

- **help は最低限機能した（条件付き）**: B は skill payload を読まず、help/error guidance/go doc/REPL/probe で全 milestone を完了した。ただし repo の `AGENTS.md` が context に入る harness 汚染があり、厳密な zero-knowledge ではない
- **skill payload は router として機能した**: C は選択した reference だけを読み、targeted `go doc` に進んだ。一方で probe/time の明確な削減は見られず、default entry/session args/missing member の誤解は残った。これらは payload に反映済み
- **配布/発見性 gap は実在する**: downstream では skill/help から参照される `examples/` と `docs/ja/` に辿れない。これは payload 内容ではなく配布設計の問題
- **task は簡単すぎた**: 両アーム全 pass。skill の限界を測るには inspect/DSL/special forms 寄りの難しい task が必要。同じ task の再測定では効果を分離できない
- **cold-agent harness の改善が必要**: org 環境が repo と AGENTS を注入する限り、Devin child session だけでは真の no-skill cold start を再現できない。次回は外部 runner/別org/明示的に汚染を含む設計のどれかを選ぶ必要がある

## 追加対応（2026-12-08）: downstream discovery path

残っていた `discovery-path` は次の形に決めた。

- full guide は binary に埋め込まない（#1503 のインタビュー方針を維持する）
- canonical copy は GitHub 上の `skills/minigo-agent-guide/`、`examples/`、`docs/ja/` とする
- `minigo help discovery` は repo-relative path だけでなく canonical URL を出す
- Go package doc にも同じ入口を置き、downstream module では `go doc github.com/podhmo/minigo` から辿れるようにする
- runtime trap の next-action hint から downstream では存在しない `docs/ja/minigo-architecture.md` への直接参照を外し、`minigo help discovery` に集約する
- skill references 内の examples/docs/ja 参照は、copy された skill 単体からでも辿れる canonical URL にする

これで downstream の利用者は guide 本文を offline binary から直接読めないが、help と go doc から canonical copy へ到達できる。offline で full guide まで必要になった場合は、別途 embedded guide または配布 mechanism の設計が必要である。今回の scope ではその制限を受け入れる。

## 対応状況と残っているアクション

- PR [#1508](https://github.com/podhmo/minigo/pull/1508)、[#1509](https://github.com/podhmo/minigo/pull/1509)、[#1511](https://github.com/podhmo/minigo/issues/1511) / [#1512](https://github.com/podhmo/minigo/pull/1512) は merge 済み
- downstream に配布可能な guide/examples の形は、上記の canonical URL + package doc 入口で対応済み
- skill の効果をさらに測る場合は、同じ task ではなく inspect/DSL/special forms を含む難しい task にし、harness の repo/AGENTS 汚染を避ける設計にする
