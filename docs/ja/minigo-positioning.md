# minigo の位置付け —— 何であり、何ではないか

リリースに向けた整理メモ。minigo が取る領域（生息区域）と、取らない領域、それに伴う機能の方向性をまとめる。実装の実態は README.md と `docs/ja/minigo-architecture.md` が正本で、ここは「なぜその形なのか」の側。

## 評価軸

スクリプト実行の体験速度は **ビルド速度 + 起動速度 + 実行速度の合算** で決まる。

- ビルドはキャッシュが効く。2回目以降の `go run`/`go build` は速い。
- 実行速度はネイティブ Go が無条件に勝る（minigo は JIT のないバイトコードインタプリタで、ネイティブ比 ~100〜150 倍が上限側の実測。`docs/sketch/ja/experiment-gosimilarity.md` と追試の `experiment-gosimilarity-reverify.md` —— 後者は wall で約150〜165倍）。

すると minigo の領域は自ずから「**キャッシュが効かない初回ビルドの遅さへの苛立ち**」への対処に絞られる。インタプリタ自体は Go でビルド済みなので、minigo 上でスクリプトを実行する経路にはビルドが存在しない —— これが価値の依存点。同じ理由で、コード生成だけでなく **テストや画面プレビューの反復** も取りうる領域になった。

## 取る領域・取らない領域

| 領域 | 判定 | 理由 |
|---|---|---|
| 入力が変わり、その都度実行するスクリプト | ○ 対象 | コード生成が代表例。stringer 的な引数駆動、gqlgen 的な設定ファイル駆動 |
| 既存アプリの一部を条件を変えて試す preview / test | ○ 対象 | `x/storybook`/`examples/storybook` の Story 実行、`minigo test`、`x/testkit` がこの形。データ取得や環境依存部分は `Bind`/`ReplaceSourceFunc` で差し替える |
| `io.Copy` や gofmt 的なストリーム処理 | △ 条件付きで速い | 両端がホスト値ならネイティブ直通（README "Performance notes"）。逆にスクリプト側で `[]byte` を1要素ずつ触る処理は boxing/copy コストが乗るので苦手 |
| eager 全読み込み + 完全型チェック（`go/packages`/`go/types` 型） | × 拒絶 | 起動コストが pitch と矛盾。部分的な型情報しか扱わない設計（AGENTS.md でも禁止） |
| スクリプトでのリポジトリ全体のフルスキャン | × 範囲外 | AST 解析だけでも実行速度で律速。gosimilarity で実測済み（同上）。走査を Go 側で行う検索（`minigo inspect`）は対象に含める |
| `go test` の完全互換代替 | × 非目標 | `minigo test` はビルドなし反復のための subset runner。Example、`testing/synctest`、並列テストなどは現状非対応で、完全互換を追わない |
| 常駐デーモン・フルセットのツール提供 | × 範囲外 | Go 製で十分。minigo は「毎回起動して即終わる」実行 + インクリメンタルな機能提供に絞る |

### AI エージェントとの競合

生成そのもの（scaffolding / vibe coding）は AI が便利で、minigo の領域ではない。残るのは **制約充足のチェックと同期** —— AI にこれをやらせると入力トークンに線形にコストがかかる。ここに Go 製ツール、または minigo スクリプトが入る。チェックが浅い（型の完全な検査を要しない）なら minigo で十分、という線引き。

## 機能の方向性

- **単純な main 実行だけでは弱い** → 柔軟なエントリーポイント指定が軸。`Engine.Run(ctx, ref, fnName)` の ref は import path / dir / `.go` ファイルの3形態で、「読む箇所と読まない箇所」を呼び出し側が分けられる。複数ファイルは `RunFiles`/`minigo run file.go...`（`docs/ja/minigo-engine.md`）。
- **実行環境を外から組み立てる** —— preview/test では本番依存をそのまま動かすより、必要な部分だけ host binding や fake に置き換えたい。`Bind` が host package を供給し、`ReplaceSourceFunc` が source package の package-level 関数を初期化前に差し替える。`NewSession` はこの差し替えを保ったままロード状態を分ける。
- **テスト実行はビルドなし反復の代表例** —— `minigo test` は `*_test.go`（外部 `foo_test` を含む）の `TestXxx(*testing.T)` を走らせる subset runner、`x/testkit` は同じ runner を埋め込み Go アプリから使う公開 API。`Options.Setup` でアプリ固有の binding/replacement を初期化前に登録できる。
- **quoted go（特殊フォーム）** —— スクリプト内で Go 構文に触れられる。`OpSpecialCall` が呼び出しを AST のままホストハンドラに渡し、`SpecialContext.Quote/Eval/Resolve*` が quoted なコード片を操作する（`examples/convert-define`）。
- **スタブで済ませる設計がコア**。LSP/fmt 等の再実装はしない（宣言や参照を引く `minigo inspect` は gopls と一部重なるが、スクリプトから使う部品として持つ。`docs/sketch/ja/exploration-code-navigation.md`）。`github.com/podhmo/minigo/host` や `inspect/stub.go` のように本体が `panic("minigo intrinsic")` の宣言だけを置き、gopls/gofmt/go doc が効く静的に正しい Go のまま実行時は intrinsic が横取りする。解釈を変えれば同じ stub が minigo 側・Go 側双方への機能提供になる（`minigo vet` は未登録 stub 呼び出しの静的検出）。
- **不足している部分**: code walk（AST/宣言の走査 —— `inspect` が半分）、code writer（生成・書き戻し —— `gen-sync` の managed block が最初の形）、LLM に渡す情報断片の収集・出力。可視化は AI 任せで十分。

## なぜリリースするのか / してこなかったのか

リリース（バージョン付け）の意味は **minigo に依存したコードを書けるようになる** こと —— バージョンを固定できる。利用側は `go.mod` で pin して、壊れない組み合わせを選べる。

一方でリリースは **ユーザーから見たインターフェイスを固定する** という側面がある。ここまでリリースしてこなかったのは、モノリポの手軽さを捨てたくなかったため —— `examples/` 内での仮想的な利用（`task-run`/`convert-define`/`gen-sync`/`extract-schema`/`minigo-generate`/`storybook`/`test-detect`）でフィードバックを集める形を取っていた。インターフェイスを固定してしまうと、その試行錯誤の余地が狭まる。

## 今後の検討

- `go run`/`go generate` 経路の `minigo-generate` への集約 —— `//minigo:generate` directive を in-process で実行する runner（`examples/minigo-generate`）。`cmd/minigo-generate` 昇格案が `docs/sketch/plan-minigo-generate.md` にある。
- 設定の探索による SSOT（single source of truth）の維持。
- 到達したら落ちる `OpTrap` の事前列挙 —— `minigo check` にするか `vet --deep` にするかは open question（`check-command`）。今の `minigo vet` は stub call と performance hint が中心で、deep trap 列挙はしない。
- watch / incremental invalidation / live reload の反復 UX。storybook の preview では実用例があるが、consumer 側への展開と一般化は残っている。
- LLM に渡す情報断片の収集・出力。`inspect` は declaration/type/value への入口を持つが、「必要な文脈だけを束ねる」側は未整備。

## 関連

- `README.md` — 機能一覧と "Currently unsupported" の境界
- `docs/ja/minigo-architecture.md` — lazy ロードと特殊フォームの内部構造
- `docs/ja/minigo-engine.md` — ref 3形態と Run/Call/ReplaceSourceFunc の使い分け
- `docs/sketch/plan-minigo-generate.md` — `//minigo:generate` の設計
- `docs/sketch/ja/experiment-gosimilarity.md` — フルスキャン負荷の実測（速度の上限側）
- `docs/sketch/ja/experiment-storybook.md` — Story 実行と preview の実験（実装は `x/storybook` と `examples/storybook`）
- `docs/sketch/ja/exploration-minigo-test.md` — `minigo test` の互換範囲の検討
- `docs/ja/open-questions.md` — 未決事項（`check-command` など）
