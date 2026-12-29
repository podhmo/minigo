# 計画: lazy loading 回帰テストセット

バグ修正の途中で、パッケージやシンボルの読み込みが意図せず eager になる回帰を検出するテストセットを作る。対象は「速さ」ではなく、実行が到達していないコードの locate/index/initialize/compile をしないという境界そのものである。

## 背景

minigo の lazy 境界は 1 段階ではない。少なくとも次の段階を分けて考える必要がある。

| 段階 | 観測するもの | eager 化したときの問題 |
|---|---|---|
| locate/index | `ImportRef` が materialize されたか、engine に package が作られたか | 実行されない import まで parse/index する |
| initialize/execute | `runtime.State`、panic する initializer | 実行されない package init や var initializer が走る |
| materialize/compile | package globals に乗った symbol、`runtime.Function.Chunk` | 呼ばれない関数やメソッドまで compile する |

panic する `init()` だけを置いた black-box テストでは initialize/execute は検出できるが、locate/index と compile を区別できない。反対に内部状態だけを見るテストは brittle になりやすい。今回は両方を組み合わせる。

## 既存テストとの住み分け

- `lazypin_test.go` は type-only member touch と value touch の init 境界を pin している。今回の土台にする。
- strict lazy conformance (`TestStrictLazyCompile`) は difffuzz case の出力が変わらないことを見る。compile-time fact の意味論のテストであり、cross-package lazy loading の inventory ではない。
- spike の C1 counter は「compile 中に init したか」の計測で、build tag が必要な診断用である。通常 CI で回る回帰テストセットとは別に保つ。

## 実装方針

`testdata/lazypin` を cross-package fixture として拡張する。entry package の 1 つのファイルに、実行する関数と実行しない関数の両方を置く。これにより「同じファイルのどこかで import が使われている」こと自体を lazy 違反の言い訳にできないようにする。

追加する依存関係は次の形にする。

```text
main
├── depa        安全に initialize できる positive control
├── depb/depc   initialize すると panic する canary
├── oddname     package clause が oddpkg な real-name canary
└── chainmid    安全に initialize できる transitive package
    └── chainleaf  initialize すると panic する transitive canary
```

主な scenario:

1. `UseOnlyA` — depa だけ initialize される。depb/depc は locate/index されない。
2. `Branch(false)` — untaken branch の depc は locate/index されない。実行側の depa だけ Ready になる。
3. `TypeQueryOnly` — `var t depb.T` は depb を index するが initialize しない。
4. `OddTypeOnly` — real package clause name 経由の type query は oddpkg だけを index する。fallback が他の import を materialize してはいけない。
5. `Convert` / `ConvertDirect` — strict lazy で conversion/call が未確定な hoisted temporary の field select でも、変換結果を正しく読み、package は initialize しない。
6. `UseChainMid` — chainmid だけ initialize される。chainmid が import する chainleaf は、使われない関数や untaken branch 経由では locate/index されない。
7. `ChainTypeOnly` — transitive type query は chainleaf を index するが initialize しない。
8. positive control — method call / var read は従来どおり initialize し、canary panic が surface する。

各 scenario は normal compile と `WithStrictLazyCompile` の両方で実行し、戻り値も固定する。少なくとも実行未到達の import を compile が materialize しないことは両方で pin する。strict 側は compile-time fact が必要な形でも index へ進まないことを追加で確認しやすいが、今回の第一目的は実行未到達コードの eager 化検出なので、difffuzz conformance の duplicate は作らない。

inventory とは別に、同じ Engine での follow-up execution も固定する。`Branch(false)` の後の `Branch(true)` は depc の init panic に到達し、`ChainBranch(false)` の後の `ChainBranch(true)` は chainleaf の init panic に到達する。`UseOnlyA` は 11 → 12 と進み、type query 済みの depb も最初の method touch で initialize される。これにより fixture から依存 edge だけ消えたときに inventory が緑のままになることを防ぐ。

symbol 側は次を見る。

- 呼ばれた関数は `Chunk` を持つ。
- 呼ばれていない関数は package globals に現れないか、現れても `Chunk == nil` のままである。
- type materialize によって作られる method function も、呼ばれなければ `Chunk == nil` のままである。

## 構文ごとの inventory

上の scenario は「どの package がどの段階まで進むか」を代表的な形で見る。`lazypin_forms_test.go` は同じ境界を構文の形ごとに見る。fixture の `forms` は、初期化すると panic する `surface` を 1 関数につき 1 つの形だけで参照する。

- 制御フロー: 短絡評価、`switch` の case、0 回の loop、早期 return、呼ばれない closure、`select`、panic の後ろ。到達しない実行で進まないことと、同じ Engine で到達させると進むことを対で見る。
- 型だけの使用: literal、container、type assertion、generics、method value など。index まで進み、initialize しない。
- const の参照: 値だけなら index まで進み、initialize しない。定数のメソッド呼び出しは、`fmt` などホスト側から呼ばれる場合も含めて initialize する（`lazypin_const_test.go`）。
- 値の使用: 関数値、method call、代入など。必ず initialize する。
- dot import、package-level 宣言、依存先の blank import と initializer、失敗した initializer が再実行されないこと、壊れた依存先が到達するまで無害なこと。

normal compile は未到達の型参照でも compile 中に index することがあり、strict lazy では index もしない。この差も mode ごとに pin しているので、normal 側が改善したら期待値を下げる。

## あわせて直す eager 化

probe で、builtin 名 `int` の run-time resolution が unnamed import の real package name fallback に入り、全 import を materialize していることを確認した。`ImportRef.LocateName` / `runtime.ImportPackageName` は package clause だけを読む非 materialize の経路なので、VM と compiler の real-name fallback はこれを使う。さらに Go では bare identifier が package を意味することはないため、VM 側では selector base と compile 側が印を付けた場合だけ real-name fallback を行う。これがないと scenario 1/2/4 は現状でも失敗する。

この修正で strict lazy compile に隠れていた別問題も見える。`unsafe.Sizeof(time.Since(t))` はこれまで import の eager materialize によって host function call を「型不明」と判定し、禁止されているはずの operand 評価でたまたま正しい size を得ていた。lazy にすると call は評価せず型だけを問う経路に進むため、bound host function の reflect signature から結果 typedef を読む必要がある。

## 却下した案

### panic canary だけの black-box corpus

却下。initialize/execute は強く検出できるが、parse/index や compile の eager 化を区別できない。修正者が「panic を出さなければよい」方向に倒れても気づけない。

### engine internals の全状態 snapshot

却下。package cache の全件 diff は fixture 変更に脆弱で、失敗理由も読みにくい。scenario ごとに「built される package」「built されない package」「compiled symbol」を明示する table-driven test にする。

### strict lazy conformance corpus へ混入

却下。あちらは compile-time fact の意味論を出力で確かめるもので、今回のように「どの package/symbol がどの段階まで進んだか」を見る inventory ではない。別の failure message にした方が修正時の手掛かりになる。
