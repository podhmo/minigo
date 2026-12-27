# 検討: コードベースの情報を引く `minigo inspect`

- status: `accepted` — gopls と重なる検索も部品として入れる（§8）。作業項目の正本は [TODO.md](../../../TODO.md)
- 日付: 2026-12-26（main 4778889、gopls v0.25.0、Go 1.27.5、4 コアで計測）
- 参考にしたもの: [.NET Agent IDE](https://github.com/nuskey8/DotnetAgentIde)、[gom](https://github.com/podhmo/gom) の `gom inspect`、[MoonBit Agent IDE](https://docs.moonbitlang.com/en/stable/toolchain/moonide/index.html)（`moon ide`）

## 1. 結論

コードベースの情報を引く読み取り専用のコマンド群 `minigo inspect` を足す。順序は次のとおり。

| 段階 | 内容 | 終わったと言える条件 |
|---|---|---|
| 1. 宣言を引く（実装済み） | `outline`、`def`、`doc`、`symbols` | ファイル全体を読まずに、名前だけから目的の宣言とその本体に着ける |
| 2. 関係を引く | `refs`、`impl`。同じ検索をスクリプトからも呼べるようにする（ここまで実装済み）。式の型をスクリプトに公開する | 参照の一覧が gopls と一致し（interface 経由の呼び出しも含む）、判定できなかった箇所は別に表示される |
| 3. 文脈を束ねる（実験の結果、作らない） | `context` | 1 回の呼び出しで、変更に必要な宣言、呼び出し元、テストがそろう |

`rename`、エラーの一覧、LSP / MCP サーバーは作らない。

ただし、参考にした 3 つと同じものを作るだけなら、価値は小さい。Go には gopls があり、v0.25.0 の CLI は名前を指定した検索と JSON 出力をすでに持っている（§3）。minigo で作る意味は、次の 3 点にある。

- **問い合わせをスクリプトで書ける。** 決まったコマンドにない問いも、ビルドなしの短い Go で書ける。
- **minigo から見た情報を出せる。** 束縛の有無や未束縛のメンバは、gopls には分からない。
- **必要な文脈を束ねる形を、スクリプトで試せる。** [minigo-positioning.md](../../ja/minigo-positioning.md) が「未整備」としている部分にあたる。決まったコマンドにはしない（§5）。

段階 1 と 2 は段階 3 の部品でもあるが、段階 3 は実験の結果、作らないことにした（§5）。

## 2. 3 つのツールの機能

| 知りたいこと | `moon ide` | `dotnet ide` | `gom inspect` | minigo の現状 |
|---|---|---|---|---|
| ファイルやパッケージの概要 | `outline` | `outline` | なし | REPL の `:ls`（名前の一覧）。`inspect.Decls` / `Methods` で書ける |
| 名前から宣言を探す | `workspace-symbols` | `symbols` | なし | なし。`inspect.Packages` と `Decls` で書ける |
| 定義と本体 | `peek-def` | `definition` | `peek-def`（位置を指定） | `inspect.Symbol` / `Pos` / `AST` で書ける |
| 型と説明 | `hover` | `hover` | `hover`（位置を指定） | 宣言は `inspect.Signature` / `Doc`。任意の式の型はない |
| API の説明を探す | `doc` | `doc` | なし（`gom info` が別にある） | REPL の `:doc`（`go doc` を呼ぶ） |
| 参照元 | `find-references` | `references` | 持たないと決めた | `pkg.Name` の形だけ、`examples/unexport` の内部にある |
| 実装している型 | 個別のコマンドはない | `implementations` | なし | `inspect.Implementers`（1 パッケージ分） |
| 公開 API の使用数 | `analyze` | `analyze` | なし | `examples/unexport`（トップレベルの宣言だけ） |
| 名前の変更 | `rename` | `rename` | 持たないと決めた | `examples/unexport` の `-w`（非公開にする変更だけ） |
| エラーの一覧 | なし（`moon check`） | `diagnostics` | なし（`gom check`） | `minigo vet`（解決できない名前） |
| エディタや索引向けの出力 | `codelens`、`gen-symbols` | `symbols --jsonl` | なし | なし |
| 依存と影響範囲 | なし | なし | なし | REPL の `:imports` / `:importers`、`minigo test --changed-since` |

取り入れたい設計は次のとおり。

- **名前で指定できる。** `moon ide` と `dotnet ide` は、行と列を知らなくても `Type::member` や `OrderStore.Find` で引ける。gom は位置の指定だけにした結果、エージェントが `rg` の結果から列を計算する作業でつまずき、外側に補助ツールが必要になった（[gom の記録](https://github.com/podhmo/gom/blob/main/docs/decisions/2026-12-06-inspect-batch-declaration-boundary.md)）。
- **出力をそのまま次の入力に使える。** `dotnet ide` は、返した `path:line:column` を次のコマンドに渡せる。
- **件数を制限し、続きがあると分かる。** `dotnet ide` は `--limit` と `--offset` を持つ。
- **コマンド名は `inspect` にする。** gom は `ide` という名前がエディタ連携を連想させるとして、[`inspect` に改めた](https://github.com/podhmo/gom/blob/main/docs/decisions/2026-12-03-gom-inspect-command-name.md)。minigo には同じ役割の `inspect` パッケージもある。

gom は参照検索を持たないと決めているが、その理由は minigo には当てはまりにくい。gom が避けたのは、コンパイラが参照の索引を持ち、更新し続ける費用である。minigo では、索引を作らずに毎回調べても 1 秒かからなかった（§4）。

## 3. gopls でできること

gopls v0.25.0 で確かめた。CLI は[安定した公開インターフェイスではなく](https://go.dev/gopls/release/v0.23.0)、名前での指定も[実験的な機能](https://go.dev/gopls/release/v0.25.0)とされている。

| 機能 | gopls の CLI |
|---|---|
| 定義、署名、説明、本体 | `gopls inspect [-json] [-src] import/path.Type.Method` |
| 参照元 | `gopls references [-json] [-limit N] [-context N] import/path.Type.Method` |
| 名前の変更 | `gopls rename`。名前で指定でき、既定では差分だけを表示する |
| 実装、呼び出し階層 | `gopls implementation` / `call_hierarchy`。名前では指定できず、位置が必要 |
| 概要 | `gopls symbols <file>`。パッケージ単位では出せず、署名も出ない |
| 名前の検索 | `gopls workspace_symbol` |

`moon ide` や `dotnet ide` の中心の機能は、Go ではすでに埋まっている。`rename` のように間違えるとコードを壊すものは、完全な型情報を持つ gopls に任せるのがよい。

速さの差も決定的ではない。参照検索 1 回の時間を比べた。

| 対象 | §4 の試作 | gopls（2 回目以降） | gopls（gopls のキャッシュなし） |
|---|---|---|---|
| go-classic-mpa-sample | 0.17 秒 | 0.67〜0.71 秒 | 2.2 秒 |
| minigo | 0.49〜0.54 秒 | 0.71〜0.73 秒 | 2.6 秒（Go のビルドキャッシュもないと 3.6 秒） |

依存モジュールを取得していない状態と、型エラーと構文エラーのあるファイルを足した状態も go-classic-mpa-sample で試したが、gopls はどちらでも参照を返した。「壊れたコードでも動く」ことは、minigo だけの利点にはならない。

## 4. 型検査なしでどこまで正確か

minigo は `go/types` と `go/packages` を使わない。それで参照を正しく引けるかが、段階 2 の成否を決める。そこで使い捨ての試作を作り、`go/types` の結果と照合した。

試作はモジュールの全ファイルを構文解析し、`x.M` の `x` の型を、宣言、代入の右辺、関数の戻り値などからたどる。依存パッケージは、必要になったものだけを読む。

| 対象 | ファイル数 | 時間 | トップレベルの名前 | フィールドとメソッド |
|---|---|---|---|---|
| go-classic-mpa-sample | 134 | 0.17 秒 | 12,708 件中 12,706 件が一致 | 7,184 件すべてを解決 |
| minigo | 530 | 0.49〜0.54 秒 | 53,495 件すべてが一致 | 30,014 件中 29,982 件を解決 |
| golang.org/x/tools | 840 | 0.59〜0.61 秒 | 65,384 件中 65,264 件が一致 | 24,974 件中 24,896 件を解決 |

「フィールドとメソッド」は、モジュール内で宣言されたものを `x.M` の形で使っている箇所の数である。

- **別の宣言と取り違えた例は見つからなかった。** ただし、解決した箇所の 4〜8%（無名の struct のフィールドなど）は、宣言の位置まで照合できていない。残りは「判定できない」になった。
- **gopls との差は、interface 経由の呼び出しだった。** `minigo.Engine.Run` の 149 件は位置まですべて同じだった。go-classic-mpa-sample の `Store.CreateUser` は、gopls の 18 件に対して試作は 17 件だった。差の 1 件は `h.auth.CreateUser(...)` で、`h.auth` は interface 型である。gopls は、`Store` が実装する interface のメソッドの呼び出しも参照に含める。変更の影響を調べるには必要なので、段階 2 では `impl` と同じ判定を使って含める。
- **トップレベルの名前の不一致は、原因が 2 つある。** x/tools の 120 件は、確認した例では試作が対応していない dot import だった。go-classic-mpa-sample の 2 件は、import path の末尾とパッケージ名が違うものだった。どちらも実装時に直せる。
- **`T{Name: 1}` の `Name` は数えていない。** フィールドの参照としては必要で、3 つの対象で 2,909〜7,719 件ある。段階 2 で対応する。
- **見ているのは 1 つのモジュールの、今の OS と build tag に合うファイルだけである。** 入れ子のモジュールと、他の環境向けのファイルをどう扱うかは決めていない。

型検査なしでも実用になると判断した。推測で埋めず、「確かな参照」と「判定できない候補」を分けて返すことが条件になる。

段階 1 の部品は、すでにそろっている。今の `inspect` だけを使って、数十行のスクリプトで試した。

- **概要:** `minigo.go`（71KB）の宣言と署名の一覧が 0.02 秒で出て、6.6KB に収まった。
- **実装の検索:** `resolve.Resolver` を実装する型を minigo 全体から 0.24 秒で探せた。gopls は 0.6 秒前後。gopls だけが見つけた 1 件は `_test.go` の中の型で、`inspect.DirOf` がテストファイルを読まないためだった。

## 5. 作るもの

### 共通の決まり

- **指定のしかた:** `import/path.Name` と `import/path.Type.Member` を基本にし、`./dir.Name` も受け付ける。`gopls` の書き方とほぼ同じで、覚え直さなくてよい。`file:line:col` は、関数内の変数を引く必要が出るまで足さない。
- **候補が複数あるとき:** 1 つを勝手に選ばず、候補を指定できる形で並べて失敗させる。
- **出力:** 既定は人が読めるテキスト、`--json` で構造化した出力。位置は `path:line:col`。
- **件数:** `--limit` で切ったときは、全体の件数を必ず出す。
- **黙って欠けさせない:** 読めなかったファイルと判定できなかった箇所は、件数と理由を出す。[#408](https://github.com/podhmo/minigo/issues/408) の「成功したふりをしない」に合わせる。

### 段階 1: 宣言を引く

| コマンド | 返すもの |
|---|---|
| `minigo inspect outline <file か package>` | 宣言の行番号、種類、署名。メソッドは型の下にまとめる |
| `minigo inspect def <symbol>` | 説明と本体のソース |
| `minigo inspect doc <symbol か package>` | 署名と説明。束縛されたパッケージでは、minigo から使えるメンバかどうかも示す |
| `minigo inspect symbols <text>` | 名前の一部が一致する宣言。モジュール全体から探す |

モジュールの中では、`Engine.Run` のように import path を省いた形も受け付ける。1 つに決まらなければ候補を並べて失敗する。

`doc` の最後の点は gopls にも `go doc` にもない。REPL の `:doc` も、束縛されていないメンバをそのまま表示する。

### 段階 2: 関係を引く

| コマンド | 返すもの |
|---|---|
| `minigo inspect refs <symbol>` | 確かな参照、interface 経由の呼び出し、判定できない候補を分けて返す。テストの中かどうかも示す |
| `minigo inspect impl <interface>` | モジュール全体で、その interface を実装する型。ポインタだけが実装する場合は区別する |

検索の本体は Go で書き、スクリプトからも `inspect.SearchIn(dir)` で呼べる。スクリプトで全ファイルを走査すると遅いが、本体が Go なら、スクリプトは結果を絞り込むだけで済む。式の型をたどる処理も公開すれば、「この型の値をログに渡している箇所」のような独自の検索も書ける。

探す範囲は、既定では今いるモジュールである。`--in <package>` を付けると、依存パッケージや、モジュールの一部だけを探す。依存のディレクトリに移って実行すると、その先の依存は移った先の `go.mod` の版になり、手元にないこともある。`--in` なら、今いるモジュールが使う版のまま中をたどれる。

使用数の集計（`analyze`）は、参照検索ができてから `examples/unexport` を載せ替えて判断する。

### 段階 3: 文脈を束ねる（実験）

`minigo inspect context <symbol>` は、対象の本体、そこから使う宣言の署名、呼び出し元、関係するテストを、指定した大きさに収めて返す。

これは参考にした 3 つにも、gopls の CLI にもない。その分、役に立つ形はまだ分からない。先に実際の変更作業をいくつか選び、個別のコマンドを使う場合と、呼び出しの回数や出力の大きさを比べる。差が出なければ作らない。

**実験の結果、作らないことにした。** 過去のコミットの直前の状態で、変更された関数を 1 つ選び、`context` が返すはずの内容に、同じコミットで変更された他の宣言がどれだけ入るかを数えた。対象は minigo の 35 コミットと go-classic-mpa-sample の 9 コミットで、起点の関数は 188 個である。

| 一緒に変更された宣言の場所 | 全体（2,052 件） | 他の変更が 5 件以下のコミット（152 件） |
|---|---|---|
| 本体から使う宣言 | 8.8% | 22.4% |
| 直接の呼び出し元 | 4.0% | 11.2% |
| 直接呼び出すテスト | 0.3% | 0.7% |
| 同じファイルの、上のどれでもない宣言 | 18.3% | 16.4% |
| どれでもない | 68.6% | 49.3% |

- **束ねても、必要な宣言はあまり入らない。** 小さい変更でも、`context` に入るのは 3 分の 1 ほどだった。関係するテストは、対象の関数を直接呼んでいないことが多い。
- **減る呼び出しは 1 回だけだった。** `def` と `refs` は対象の名前だけで決まるので、同時に実行できる。`context` で省けるのは、本体を読んでから、使っている宣言を `def` や `doc` で調べる 1 回である。
- **その 1 回のために、使わない署名が増える。** 本体から使う宣言 3,352 件のうち、一緒に変更されたのは 5.4% だった。署名の大きさは中央値で 0.3〜0.7 KB だが、大きい関数では 4 KB 近くになる（minigo の上位 10%）。本体を読んでから、必要なものだけを調べるほうが小さく済む。

この測り方で分かるのは、一緒に変更された宣言だけである。読むだけで済んだ宣言は数えていないし、エージェントに実際の作業をさせた比較もしていない。まとめて返す形が必要になったら、`inspect.SearchIn` を使うスクリプトで試し、役に立った形だけをコマンドにする。

## 6. 作らないもの

| 機能 | 理由 | 代わり |
|---|---|---|
| `rename` | 1 件の見落としでコードが壊れる。「判定できない」が残る方式では安全にできない | `gopls rename` |
| `diagnostics` | 型検査を持たない | `go build`、`go vet`。minigo 固有のものは `minigo vet` |
| 位置を指定する `hover` | 主にエディタのための機能。名前での指定で足りる | gopls |
| `codelens`、`gen-symbols` | エディタや外部の索引のための出力 | `--json` |
| LSP / MCP サーバー、常駐 | 毎回起動してすぐ終わる使い方に絞る | gopls |

## 7. 位置付けとの関係

[minigo-positioning.md](../../ja/minigo-positioning.md) には、この案とぶつかる記述が 2 つあったので、あわせて書き換えた。

- **「LSP/fmt 等の再実装はしない」:** LSP の代わりは目指さず、§6 のものは作らない。ただし、段階 1 と 2 は gopls と一部重なる。
- **「リポジトリ全体のフルスキャンは範囲外」:** 根拠は、スクリプトで全体を走査したときの遅さにある。段階 2 は走査を Go で行うので、対象外にするのはスクリプトでの走査だけにした。

## 8. 判断の記録

- **gopls と重なる検索も、部品として minigo に入れる。** podhmo が決定（2026-12-26）。gopls に任せて、段階 3 と minigo 固有の情報だけを作る案は採らなかった。
- **`refs` は、同じ名前とシグネチャの別のメソッドも挙げる。** 予備知識のないエージェントに使わせると、`Store` のメソッドの `refs` だけでは、`ScopedStore` を受け取る interface 経由の呼び出しに気付けなかった（2026-12-27、[experiment-inspect-cold-agent.md](./experiment-inspect-cold-agent.md)）。
- **`context` は作らない。** 「差が出なければ作らない」という条件に従った（2026-12-26、§5 の実験）。
