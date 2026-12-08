# エージェント向け知識注入と discovery 導線の設計

- 日付: 2026-12-08
- issue: [#1503](https://github.com/podhmo/minigo/issues/1503)
- 関連: [#408](https://github.com/podhmo/minigo/issues/408)（LLM向けCLIインターフェイスの方法論）
- status: 採用方針。個別コマンドの追加や変更は別PRで検証する

## 目的

minigo を使うエージェントが、事前知識を持たない状態でも、次の3つを混同せずに知識へ到達できるようにする。

1. **初期注入**: 作業開始前に必ず入れる最小限の usecase router と禁止事項
2. **必要時注入**: task/usecase に応じて参照する deep reference
3. **問い合わせ**: API inventory や個別シンボルの正確な形をその都度調べる query mechanism

gom の agent guide 構成を直接コピーするのではなく、minigo では「Go のソースを lazy に実行する interpreter」という対象に合わせて、**go doc で答えられるものは go doc に任せ、docs/ja には判断と罠だけを残す**。

## インタビューで決まった前提

- 第一対象は **minigo を Go ライブラリとして埋め込む利用者** と **minigo CLI を使う利用者**。
- repo contributor は第二優先の対象。repo 専用知識は利用者向け payload に混ぜない。
- agent-facing skill は **英語**で書く。`docs/ja/` は日本語正本としてリンクする。
- canonical な skill は repo 内 `skills/` に置き、`.devin/skills/` から symlink で露出する。
- binary embedded `minigo guide` は今回の正にしない。
- API inventory は `go doc` / `go doc -all` を第一の query mechanism にする。不足する部分だけ references に書く。
- runtime trap / host boundary mismatch は、まず next-action hints と docs リンクで誘導する。trap taxonomy や `minigo explain` は今回作らない。
- skill は minigo 採用後に読むものなので、minigo の説明や採用判断ではなく usecase 別の使い方を中心にする。
- 実装は GitHub stacked PRs で層を分ける。

## 対象読者と最初の問い

| 対象読者 | 最初の問い | 初期注入で必要なこと |
| --- | --- | --- |
| CLI user | `minigo run` / `test` / `repl` をどう使い分けるか | ref の形、`--`、bound/source boundary、trap は実行到達時の失敗であること |
| embedding user | Go アプリからどう実行・差し替えるか | `NewEngine`、module context、`Run`/`Call`/`Package`、`Bind`、`ReplaceSourceFunc`、`NewSession` の責務 |
| tool author | inspect や special forms でどうツールを作るか | quoted Go、stub intrinsic、inspect の source/bound の差 |
| repo contributor | repo 内でどう検証し、どこを正とするか | AGENTS.md、todo-md、difffuzz/casefuzz/realworld、architecture docs |

## knowledge map

| 知識 | 初期注入 | 必要時注入 | query | 正本 |
| --- | --- | --- | --- | --- |
| minigo の位置付けと適用領域 | 2-3文 | positioning | なし | `docs/ja/minigo-positioning.md` |
| lazy VM / trap contract | 必須 | architecture | runtime trap message | `docs/ja/minigo-architecture.md` |
| ref の3形態と nested module 境界 | CLI/embeddingの基本として必須 | engine guide | CLI help | `docs/ja/minigo-engine.md`, README |
| host binding と source interpretation | 必須 | host boundary reference | `go doc github.com/podhmo/minigo` | `docs/ja/minigo-engine.md` |
| `ReplaceSourceFunc` / `NewSession` | embedding user のみ | engine guide | `go doc` | `docs/ja/minigo-engine.md` |
| special forms / quoted Go | DSL tool task のみ | special-form reference | `go doc` + examples | `docs/ja/minigo-architecture.md`, examples |
| inspect API | 概略のみ | inspect reference | `go doc github.com/podhmo/minigo/inspect` / `go doc -all` | `docs/ja/inspect-api.md` |
| CLI command inventory | `minigo help` に任せる | examples topic | `minigo help <cmd>` | CLI help |
| REPL commands | 概略のみ | REPL使用時 | `:help` | `cmd/minigo/main.go` |
| repo workflow | repo task のみ | repo-dev skill | なし | AGENTS.md, `.claude/skills/` |
| examples の使い分け | task router に1行ずつ | examples README | なし | `examples/README.md` |
| 未決事項 | 入れない | design変更時のみ | なし | `docs/ja/open-questions.md` |

## 層構成

### Layer 0: 常時注入（AGENTS.md）

最小限の router だけを置く。本文を持たない。

- minigo を使う/埋め込む/改造するときに最初に読む skill
- repo 開発時に従う workflow skill
- 「inventory を覚えず、go doc/help/query で確認する」方針

### Layer 1: cold start payload（`skills/minigo-agent-guide/SKILL.md`）

最初に読む payload。対象は CLI user と embedding user。

含めるもの:

- usecase 別の最初の行動と routing table
- usecase 別 fast playbook
- 操作を変える制約（trapは実行到達時の失敗、bound/sourceは別物、host境界はコピー中心など）
- inventory を query へ逃がす rule

含めないもの:

- 全関数・全コマンドの inventory
- repo 開発手順
- 長い設計経緯
- `docs/ja` の逐語的な複製

### Layer 2: task references（`skills/minigo-agent-guide/references/`）

必要になったときだけ読む英語 reference。日本語正本への provenance link を持つ。

候補:

- `embedding.md` — Engine API、session、replacement、host binding
- `cli.md` — CLI と embedding の使い分け、script test ownership
- `inspect-and-special-forms.md` — source analysis/generation、inspect、stub intrinsic、quoted Go
- `traps-and-boundaries.md` — usecase別 failure triage、host/source選択、next-action
- `examples.md` — examples の使い分けと写経先

### Layer 3: query mechanism

inventory は docs に転写しない。

- Go API: `go doc github.com/podhmo/minigo`, `go doc -all github.com/podhmo/minigo`
- script向けinspect API: scriptでも `github.com/podhmo/minigo/inspect` をimportし、repo内の宣言は `go doc github.com/podhmo/minigo/inspect` / `go doc -all github.com/podhmo/minigo/inspect` で調べる
- CLI: `minigo help`, `minigo help <topic>`
- REPL: `:help`, `:ls`, `:doc`, `:comp`, `:imports`
- 実行時の失敗: next-action hints と該当 docs へのリンク

`go doc` で答えられないものだけ references に書く。代表例は bound/source の差、host boundary の値コピー、trap contract、docs/ja にしかない設計判断である。

## downstream での配布導線

full guide は binary に埋め込まない。代わりに、`minigo help discovery` と Go package doc から canonical URL へ進める形を正とする。

- guide: `https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide`
- examples: `https://github.com/podhmo/minigo/tree/main/examples`
- Japanese design docs: `https://github.com/podhmo/minigo/tree/main/docs/ja`

repo checkout 内では同じものが `skills/minigo-agent-guide/`、`examples/`、`docs/ja/` にある。offline binary だけで full guide を読むことはこの scope では保証しない。API inventory は引き続き `go doc` / CLI help / REPL query を正とし、guide 本文の配布と inventory query を混ぜない。

## skill snippet verification

agent-facing payload である `skills/minigo-agent-guide/` の Go code fence は `internal/skillsverify/skills_test.go` で検証する。検証 harness は agent 配布知識ではないので `skills/` に置かない。対象を skill に限定するのは、cold start で読む例が壊れると discovery 自体が壊れる一方、`docs/ja/` や `docs/sketch/` には設計上の断片・歴史的な例・意図的に成立しない例が混ざるためである。

fence の info string は、検証だけの機械語彙ではなく、coding agent が読んで host/script boundary を判断できる語彙にする。

- `go host-fragment`: host 側 fragment。標準的な `Engine` / `Run` harness に埋め込み、`go test` で compile する
- `go host-file`: 完全な host Go file。`go test` で compile する
- `go script`: 完全な minigo script。`minigo run` で実行できることを確認する

plain `go` fence は reject し、例を追加した人が host/script boundary を明示するようにする。`entry=Name` で script entry function を変えられる。

意図的に unsupported な構文は agent が写経する executable payload にしない。unsupported surface は prose と next-action で説明し、実際の失敗挙動は interpreter/CLI 側のテストで保証する。これにより、agent guide には「読者がそのまま使うための例」だけを残し、検証のためだけの negative example や `want=...` のような機械専用メタデータを混ぜない。shell command inventory は実行せず、`minigo help` / `go doc` の query を正とする方針を維持する。

## stacked PRs

1. **docs-only**: この設計メモを追加する（このPR）。
2. **agent guide**: canonical `skills/`、`.devin/skills` symlink、AGENTS.md router、`minigo-agent-guide` と references の初版を追加する。
3. **CLI discovery**: `minigo help` の discovery 導線を改善し、trap/next-action の案内を docs リンク中心で追加する。

各PRは独立してreviewできるが、上の層は下の層の用語と配置に依存する。

## 評価

導入後は #408 の方法論に従い、前提を持たないエージェントで次の task を試す。

- CLI: script を実行し、`--` と ref の違いを正しく扱える
- embedding: 小さなGo hostから `Run`/`Call`/`Bind`/`ReplaceSourceFunc` を使える
- inspect: `go doc` と references から inspect API を選べる
- failure: unbound host / unsupported syntax / nested module ref で次の行動を選べる

評価レポートは `docs/sketch/ja/` に追加する。構文が通ったかだけではなく、最初にどの文書を発見したか、probe回数、誤った前提をどこで修正できたかを記録する。
