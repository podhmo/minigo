# リアーキテクチャ後の判断記録

この文書は、2026 年 11 月のリアーキテクチャで確定した判断のうち、将来の変更でも必要になるものだけを残したものである。移行当時のタスク分解、行番号、計測の生データ、スキャナの再現手順は意図的に残さない。それらはコード、テスト、merged PR、git history が正確な情報源である。

計画時点の設計は [plan-rearchitecture.md](./plan-rearchitecture.md) にある。ここでは、実装してみて確定した境界、却下した選択肢、再検討するときの条件を記録する。

## 所有権とライフタイム

- ソース由来の定義は共有し、実行が作る状態は 1 つの Session が所有する。これがリアーキテクチャの中心である。
- `PackageImage` は公開後は不変である。初期化結果、グローバルの `Cell`、実行可能な `Function`、Session 内で intern された `TypeDef`、host を捕捉するクロージャ、解決結果を持つ `ImportRef` を入れてはいけない。import spec のようなテキスト情報は共有してよい。
- `PackageInstance` は 1 つの Session に属し、globals、初期化状態、実行時の `ImportRef`、materialize キャッシュを持つ。別 Session の `PackageInstance` を `Call` / `EvalExpr` に渡すのは誤用として拒否する。
- `ParseCache` と `IndexCache` は「同じソース版を要求するすべての Session」が再利用単位である。ファイル内容が変われば新しい AST/index を発行し、旧 Session が保持している AST/index は書き換えない。
- 重い資産監査は既定にしない。所有権チェックは常時行い、AST/index の完全な監査はオプトインに分けた。完全監査は正しいが、通常実行ではコストが支配的になるためである。

## 宣言への問い合わせとコンパイル時の事実

- 宣言や型への問い合わせは `IndexedOnly` / `AllowIndex` のポリシーを持ち、どちらも初期化やスクリプト・ホストコードの実行を含まない。
- 結果は `Found` / `Missing` / `Deferred` / `Failed` の 4 種類である。`Deferred` は「まだ答えられない」だけで不正な Go ではない。nil や false で「ない」と「まだ分からない」を混ぜてはいけない。
- コンパイル時の問いはヒントと事実に分ける。ヒントは速くするだけなので、得られなければ捨ててよい。事実は意味論を決めるので、答えるか、実行時に解決する Deferred として残すか、`TRAP` にするかのどれかにする。決して捨てない。
- `WithStrictLazyCompile` はこの契約の受け入れテストである。コンパイル時に答えられなくても、意味論に必要な事実が実行時に同じ診断・同じ結果へ到達することを確認する。
- `stampVarTyps` / `stampInferredTyps` と `OpLocalTyp` / `OpGlobalTyp` / `OpUpvalTyp` はコンパイル時問い合わせではなく、セルにスタンプされた宣言型を実行時に読む経路である。Deferred 設計とは独立に既に遅延解決しているので、chunk 側の事実へ置き換えない。
- `semantics` は `runtime` / `vm` / `compile` を import せず、`runtime.Value` を受け取らず、実行もしない。同一性、代入可能性、変換可能性、インタフェース充足は別々の問いとして扱う。
- 型判定とジェネリクス単一化は現行の実行側境界に残す。これらは `*runtime.TypeDef` を扱うため、`runtime` を import しない `semantics` に移すには実行時型表現の重複が必要になる。宣言側から `TypeID` だけで問い合わせたい呼び手が出たときに、初めて `semantics.Service` へ判定 API を足す。

## 型の同一性と host twin

- 型の同一性は `reflect.Type` ではなく `TypeID` で考える。source の named 型は宣言のあるソース版・パッケージ・位置・型引数、bind された host 型は表している型のパッケージパス・名前・型引数、無名型は構造的なキーで区別する。
- `reflect.Type` をキーにできない代表例は、同じ host 型を異なる意味で運ぶ box と、同じ運搬型を共有する別々の typedef である。
- Session 内の intern 表は `TypeID → *TypeDef` の高速経路である。typedef のポインタ同一性は Session 内だけの話であり、Session をまたぐ型同一性の根拠にしない。
- `HostNamedIs` / `HostTwinOf` は型同一性の根拠としては使わないが、名前付きスカラーの payload を typedef の下に tag してよいかという変換安全性の問いには必要である。この問いは型同一性より狭いので、intern の回答で置き換えられない。helper は `internal/hostbridge` に置く。

## VM、hostbridge、capability の境界

- `vm` は `reflect` を直接 import しない。`internal/hostbridge` の `TypeOf` や `Type` のようなデータ寄りの型情報 helper は使ってよいが、marshal、adapt、host↔script の構造変換のような実行ロジックは `hostbridge.Marshal` への hook 注入か `hostbridge.Lift` 経由に限定する。単なる別名の追加を境界の改善とみなさない。
- `VMCaller` は公開 ABI 上の union として残す。観測だけで呼び出し能力を使わない引数は `runtime.CallerRef` に絞る。一方、`BuiltinFunc.Fn` や yield のような署名固定の callback で、受け取った caller を渡すだけの経路まで無理に細分化すると、VM が必要な側に合わせる二重の型付けが増えるだけなので `VMCaller` のままにする。
- host callback のうち member 操作だけを使う経路は member-only capability に絞る。ただし `toReflectValue` / `CallCatching` / callback 本体など VM 境界そのものが必要な箇所は `VMCaller` を残す。
- Session 固有の可変パッケージ変数は持たない。計測カウンタ、明示的にプロセス共有するキャッシュやプール、テスト専用ノブは根拠付きで残す。新しい可変パッケージ変数には、この分類のどれに入るのかという説明を要求する。parser レベルの自動検査は誤検出が多いので CI には組み込まない。

## 実行表現

- ローカルスロットは、コンパイル時に escape を証明できるものだけを事前に box する。証明できない参照は `localCell` が実行時に昇格する。昇格は性能コストだが正しさの問題ではない。静的な boxed 率と動的な昇格回数は別の指標として扱う。
- 引数のその場渡しができるのは、spread のない通常の `OpCall` だけである。spread は窓の形が合わず、defer/go/host callback/spawn は呼び出し側 frame より長生きするため、コピーまたはスライス経路が必要である。
- `bytecode.CallSite` は呼び出し地点に静的な情報を持つ。一方 `callTyps` は defer 登録時にしか得られない実行時解決値であり、generic 束縛や spread 実引数で registration ごとに変わる。site 共有の静的メタデータの重複ではないので、frame 側バッファを削ったあとも registration 側に残す。
- `OpEvalFragment` は通常実行の経路に残す。型 selector、複合リテラルのキー、配列長は「利用側のスコープ」ではなく「宣言ファイルのスコープ」で評価しなければならず、そのスコープは lazy 初期化のためコンパイル時には確定しない。ただし fragment のコンパイル結果は site ごとに不変なので cache する。

## stdlib binding

- stdlib bind はパッケージ単位で遅延構築する。typedef 検索、import、`Bound*` クエリ、vet など、bound パッケージを必要とする入口は必要に応じて install を起動しなければならない。特に、対象パッケージを script が直接 import しなくても、他の host 値経由でその型が流れてくる。
- 明示的な `Engine.Bind` は既定テーブルより優先する。既定テーブルの構築中に明示 Bind が完了した場合も、既定テーブルで上書きしない。
- Session ごとに変わる状態は `bind.Env` などの factory 入力から作る。`text/template.FuncMap` の typedef は Session ごとで、最初に作った Engine のものを共有しない。
- 生成できるのは単純な signature の bind だけである。slice backing を直接書く、callback を変換する、host の特別なエラー形を扱うような adapter は生成せず手書きを残す。

## 後送りまたは却下した最適化

- **コンパイル済み Chunk の Session 間共有**: 今はしない。共有するには、typedef intern とコンパイル済み関数を `PackageImage` 側へ移し、`CallSite` から Session 依存参照を除き、method cache に `(env/package, epoch)` 相当の guard を足す必要がある。起動コストは既に小さく、主な支配コストは parse 側なので、共有だけでは動機が弱い。
- **bind テーブルの Session 間共有**: しない。`NewSession` のコストは既に小さく、`bind.Env` の所有モデルをさらに変える理由がない。起動コストが再び問題になった場合だけ再検討する。
- **シンボル単位の materialize**: しない。index が全ファイルの AST を必要とする以上、支配的な parse コストは per-symbol lazy では除去できない。再検討する場合は realworld ワークロードで locate / parse / index / materialize を分離し、per-symbol lazy が除去できる上限だけで評価する。「parse が支配的」という事実だけを根拠に始めない。
- **tagged `Value`**: しない。boxing の実行時コストが単独で約 15% を超える場合だけ再検討する。判定には静的な boxed 率ではなく、スロット昇格とスカラー boxing を分けた CPU/alloc 計測を使う。

## 意図的に残さなかったもの

次の情報は移行当時には必要だったが、現在の正本ではないため残さない。

- 完了した M/P 番号付きタスクの実行ログ
- 当時のファイル行数、関数ごとの呼び出し回数、行番号付きの移植表
- ベンチマークの生の計測値と、その比較に使った一時的な手順
- VMCaller 使用箇所を数える使い捨てスキャナ
- 個別 PR の積み順と途中状態の完了条件

これらを参照したい場合は、root の `TODO-archive.md`、merged PR、git history を使う。
