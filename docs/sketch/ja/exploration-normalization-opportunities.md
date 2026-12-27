# 正規化で効かせられそうな箇所の調査

- status: `survey`
- date: 2026-12-28
- scope: `main` (67cfeeea) のコードリーディング。初版は未計測。§3 に実装後の比較を追記した。

## 要約

最初の変更には **型引数の束縛（Binds）をキーに書き出す処理の共通化** を勧める。現役の二つの実装で同じ順序と形式が必要で、型を識別できない場合だけ判断が異なる。既存のキーを変えずに重複を減らせる。型全体の intern 完了を待つ必要もない。

優先順位は、何を同じとみなすかが明確で、変更前後の振る舞いを比較しやすい順にした。候補間の速度の比較は未実施。以下の候補番号は参照用で、着手順は次の通り。

| 順 | 最初に扱う範囲 | ここで止める理由 |
|---|---|---|
| 1 | 束縛の列挙と出力（候補1の別案） | 共有できない型の扱いは利用側ごとに違う |
| 2 | 制約のうち、束縛済みの複合型の比較（6） | 未推論の型変数には別の判定が要る |
| 3 | 宣言から確定したフィールド経路の受け渡し（3） | メソッドとの競合や値に依存する探索は残る |
| 計測後 | host の埋め込み探索（2）、署名比較（5）、大域名解決（4） | 既存のキャッシュが外れる頻度と、共有する情報の構築費で順序が変わる |

正しさに関する具体的な不一致を再現できた場合は、その回帰テストと修正を先行する。1〜3 は独立して進められる。

## 観察したパターン

今回「正規化」と呼びたいのは、同じ問いの答えを覚えることではなく、次のような表現側の統一である。

- 同じ実体を1つの canonical descriptor に寄せる（例: session ごとの TypeID → TypeDef intern）
- AST spelling や reflect.Type から、その後の問い合わせに必要な shape を一度だけ導出する
- bytecode operand を「生の名前」ではなく「lazy さを保った resolution plan」にする
- string key への途中変換を減らし、comparable な構造体や interned pointer で比較する

既に良い例もある。

- `internal/runtime/symbol.go` の `SymbolID` は package path と name を分けた構造化 identity
- `internal/bytecode/bytecode.go` の `Chunk.Boxed` は escape 判定を compile-time fact として正規化している
- `typeid.go` の TypeID intern は「アドレスではなく identity で型を束ねる」方向として正しい
- `internal/hostbridge/valueof.go` の nil host type まわりは reflect.Type を canonical な単位として扱えている

site ごとの記録には、現在の命令で使う解決結果を短い経路で再利用する役割もある。複数の site が同じ型を参照するだけでは、型ごとに全メンバーを列挙する費用を回収できるとは限らない。

## 横断の見え方: 型 identity の key/spelling が複数系統ある

少なくとも次の系統が並行している。

| 系統 | 場所 | 役割 |
|---|---|---|
| `TypeID` | `typeid.go:13-62` | session 内の TypeDef intern key |
| `TypeTag` / `TypSpelling` | `internal/runtime/typetag.go`, `internal/runtime/typedef.go` | map key・型比較・spelling |
| `minireflect.Env.keyOf` | `internal/minireflect/rtype.go:254-326` | reflect facade の RType intern key |
| compile の `namedTypID` | `internal/compile/typehint.go:2023-2140` | operand assignability gate の compile-time identity |
| vm の `typeExprName` | `internal/vm/assert.go:201-253` | constraint/type spelling の近似 |
| legacy `writeTypeKey` | `internal/runtime/package.go:641-756` | 旧 generic instantiation key |

### 何を同じとみなすか

| 入力例 | 必要な区別 | 実装上の境界 |
|---|---|---|
| `type A = int` と `type B int` | A は int と同一。B は別の型だが `~int` を満たす | `typeIDOf` の alias 展開と `satisfiesTypeElem` の外側の型を剥がす処理を分ける |
| 同名のローカル型、再 parse 後の宣言 | 宣言やソースの版を区別する | compile の `namedIdentOf` は手元の宣言を Spec で識別。実行時の source TypeID は package path・File・宣言位置・型引数を含む |
| `[3]T` と `[4]T`、`map[int]T` と `map[string]T` | 要素型だけでは区別できない | `typeIDOfSlow` は Anon と Pkg があれば TypeTag を利用。Elem から組み立てる分岐でも長さやキー型を補う |
| 同じ host 型の別の代理表現、同じ箱を使う別の型 | 表す型が同じ場合だけ共有する | `HostIdent` や proxy 対応を使う。箱の reflect.Type だけでは決まらない |
| ローカルなジェネリック型と外側の型引数 | 宣言が同じでも捕捉した引数が違えば区別する | `typeIDOfSlow` の OuterArgs と `instTypeKey` の外側の引数を維持する |

たとえば `minireflect.Env.keyOf` はローカル型を Spec と束縛で識別し、組み込みの byte/rune と同名のユーザー定義型も区別する。compile の `namedIdentOf` は無名型や型パラメータには答えを返さない。各段階で得られる情報が違うので、共通化の前に「判定できない」という結果も含めて比較する。

## 候補

### 1. 型 identity の利用箇所を整理する

**先に試す別案**

`typeid.go` の `Engine.instKey` と `internal/vm/generic.go` の `VM.instBindsKey` は、どちらも map の名前をソートして `|名前=TypeID` を順に出力する。たとえば V、K の順に登録しても K、V の順になる。この処理だけを両者が利用できる `internal/runtime` に置き、既存の builder と、型を識別する関数を引数に取る。新しい常駐表は要らない。

| 入力 | コンパイル済み chunk 用の Engine | インスタンス用の VM |
|---|---|---|
| 空の束縛 | 宣言・ファイル・関数名の部分を残す | 空の断片を成功として返す |
| 安定した TypeID がある | 名前順に出力 | 同じ |
| TypeID が空または `?` の TypeDef | `@%p` でそのオブジェクトに限定 | キーを作らず通常の処理へ戻る |
| nil または TypeDef 以外 | キー生成失敗 | キー生成失敗 |

失敗時は途中まで書いたキーを破棄する。VM 側は `deferred.go` などでも使うので全呼び出し元で失敗時の経路を維持する。`instFuncKey` の明示引数や `instTypeKey` の制約の版は利用側に残す。制約名の再宣言で以前の特殊化を再利用してはいけない。

旧 `runtime.InstKey` の呼び出しは `internal/runtime/instkey_test.go` に残っている。削除は独立した整理とし、まず `TestInstKey` の順序不変性を現役のキーでも確認する。旧テストの OuterSpell（表示用の文脈）と現行の OuterArgs（捕捉した型引数）は意味が違う。旧テストの期待値をそのまま新しい型の同一性に持ち込まない。削除自体に実行時の高速化は見込まない。

**より広い移行を考える場合**

`typeid.go` は TypeID を canonical string として作り、session ごとの intern 表で TypeDef を束ねる。一方で、`internal/vm/assert.go:1438-1469` の `sameTypedef` は intern 後でも pointer/key が合わない場合に `tdName` による spelling 比較へ落ちる。その `tdName` は `typeExprName` を使い、`struct{}` / `func()` / `interface{}` を潰す lossy な表現なので、呼び側は `lossySpelling` で補強している。

**正規化の方向**

- 安定した identity が得られる生成点だけで intern する。空や `?` は共有しない。
- `minireflect.Env.keyOf`、compile の `namedTypID`、constraint の `typeExprName` が必要とする概念を TypeID / semantics.TypeRef のどちらに載せるか決める。
- 旧 `InstKey` / `AppendTypeKey` / `writeTypeKey` の削除時には `Package.SetInstChunk` 周辺の参照コメントも直す。
- `sameTypedef` の lossy fallback は、intern できない TypeDef が残る限り必要だが、目標としては fallback 自体を消すか、明確に「未正規化入力専用」と分けたい。

**期待効果**

- pairwise / per-site memo に頼る前に、pointer equality か TypeID equality で済む領域が増える
- lossy spelling に由来する保守的すぎる判定・誤判定の余地を減らせる
- 型 identity を巡る設計の説明可能性が上がる

**注意点**

- source version（再 parse）と REPL redeclaration の意味論は TypeID に既に織り込まれているので、単純に reflect.Type や package+name へ潰すのは逆方向である。
- function-local type、outer type args、host proxy carrier は落とし穴が多い。上の対応表にある境界ごとに同一視する例と区別する例を対でテストする。

### 2. host member metadata を reflect.Type ごとの canonical shape にする

**現状**

host selector は `internal/vm/selectsite.go:24-49` の `selectSlot` に type-level resolution を入れ、`internal/vm/composite.go:430-540` では host method の `reflect.Method.Index` を site ごとに覚える。コメントにあるとおり host method set は static なので、これは正しい caching ではあるが、reflect.Type という本来 canonical な単位ではなく instruction site ごとに結果が複製される。

さらに `internal/hostbridge/members.go` の `HostMemberInner` / `HostMethodInner` / `HostPromotedMethodInner` は、field/method の promotion depth を調べるたびに reflect.Type を再帰的に歩く。ここで必要なのは query result cache ではなく、型ごとの member metadata である。

**正規化の方向**

まず匿名フィールドの宣言順・型・位置だけを取り出し、名前ごとの探索は残す案と比較する。`internal/hostbridge/members.go` の `MethodInner` はポインタ経由かどうかを伝えながら最小深度を探す。`inspect/host_shape.go` の `hostPromoDepthSeen` はポインタのメソッド集合も調べ、最初に見つけた経路を返す。共通にできる入力と、各探索が選ぶ結果を分ける。

特に、外側と埋め込み先がともに M を宣言する場合、reflect のメソッド一覧からは M がどこで宣言されたかを確定できない。推定した深度を全利用者の確定情報にすると、この近似まで共有してしまう。厳密な宣言情報が要る場合は、宣言を参照できるバインディング生成時に付与する案もある。

同じ型の多数の名前を複数 site から引く負荷で探索が支配的なら、`HostShape` にフィールドの index path やメソッドの index を持たせる。T と *T、通常の型と `type Wrap Base` で使えるメソッド集合を区別する。

**期待効果**

- `MethodByName` / embed walk / depth walk の重複を型単位で消せる
- selector cache の key design が単純になる
- `hostbridge/members.go` と `inspect/host_shape.go` に散らばる host promotion 判定を寄せられる可能性がある

**注意点**

- unexported field visibility は呼び出し側 package に依存するので、shape は「member existence/depth」と「visibility判定」を分ける必要がある。
- `ScriptMethoder` のような instance-scoped member は canonical shape に入れられない。

### 3. script member shape を TypeDef/type version の canonical shape にする

**現状**

`structMember` の type-level answer は instruction site の `selectSlot` に入る。一方、declaration-level field path は `internal/source/fieldpath.go:73-129` の `FieldPaths` が `(TypeID, name)` の `sync.Map` に memo し、経路が見つかった場合は hit ごとに `[]int` を defensive copy している。

**先に試す別案**

`FieldPaths.OfKeyed` → `Engine.fieldPath` → VM の順に、宣言から得た経路を誰が変更できるかを追う。現状の `OfKeyed` は呼び出し側が `Index` を変更できる契約なので、コピーだけを外すと次の検索結果まで書き換えられる。

まず VM 向けに内部のスライスを公開せず、長さと各位置を読める経路型を用意する。変更可能な `[]int` を要求する境界でだけコピーする。`selRes` と `fieldRefSlot` で経路を共有できても、後者が保持する到達先の型や、前者のメソッドとの競合判定は別に扱う。

`Found` と `Missing` だけが保存対象。`Missing` はフィールドがないという意味で、メソッド探索は続く。`Deferred` と `Failed` は保存せず、現在のフックではどちらも未決定として値側の探索に戻る。型ごとの全経路を先に構築すると、使わない埋め込み先の index まで読み得る。複数の名前で同じ宣言を繰り返し辿る費用が確認できた段階で、型ごとの `MemberShape` を検討する。

**期待効果**

- 同じ経路を複数の site で使う場合に、経路のコピーと割り当てを減らせる
- 宣言から分かる位置と、実行時の値から決めるアクセス方法を分けて検証できる

**注意点**

- method set は REPL graft で変わり得るので、現行の `MethodSetEpoch` 相当の version は必要。immutable shape を versioned object として差し替える形にすると cache invalidation より分かりやすい。
- value-dependent resolution（interface に入った値、nil embed、promoted host field）は shape に確定できない。ここは残す。

#### 読み取り専用の経路を導入した結果

`runtime.FieldPath` は添字の配列を公開せず、長さ・各位置の読み取りと、先頭を飛ばした経路の取得だけを許す。宣言の探索で作った配列を `FieldPaths.ReadOnly` から VM に渡し、セレクタとフィールド参照が共有する。`OfKeyed` は引き続き呼び出し側が変更できる配列を返す。未解決時は値側で探索し、命令に未解決の結果を保存しない。

比較対象は #1720 の `60883312` に同じベンチマークを載せたもの。`type E struct{ X int }; type S struct{ E }` の `s.X`（経路は [0, 0]）を測った。Go 1.27.5、linux/amd64、Xeon Platinum 8573C。CPU を一つに固定し、変更前後の実行順を毎回入れ替えて各10回測った中央値を示す。

```sh
go test -run '^$' -bench '^BenchmarkDeclaredFieldPath$' -benchmem -benchtime=250ms -cpu=1 -count=10 .
```

| 経路 | 時間 ns/op（前 → 後） | 割り当て B/op（前 → 後） | 回数 allocs/op（前 → 後） |
|---|---:|---:|---:|
| 初回 | 1392 → 1369 | 856 → 824 | 15 → 13 |
| 経路の再取得 | 106 → 74 | 16 → 0 | 1 → 0 |
| OpSelect / freshSite | 1697 → 1553 | 680 → 664 | 10 → 9 |
| OpSelect / sameSite | 1038 → 1169 | 496 → 496 | 5 → 5 |
| OpFieldRef / freshSite | 1337 → 1603 | 656 → 640 | 9 → 8 |
| OpFieldRef / sameSite | 1111 → 1119 | 576 → 576 | 6 → 6 |

初回は解析済みの index と TypeID を再利用し、経路の探索サービスを毎回作り直す。VM の測定はコンパイルとパッケージ読み込みを除き、解決済みの埋め込み型を使う。別の命令を模した `freshSite` は毎回空の site を作る費用も含む。`sameSite` は同じ命令の記録を繰り返し使う。両者とも VM の呼び出しを含む。

保持量は別の実験で確認した。空の site を10万個用意してから、同じ経路で全 site を埋める前後に GC を実行し、配列を生存させたまま `runtime.MemStats.HeapAlloc` の差を個数で割った。3回とも、1 site あたり `OpSelect` は約160 → 144 B、`OpFieldRef` は64 → 48 B。これは2個の int を持つ配列を site ごとに保持せずに済む差に相当する。

**次の判断**。同じ命令の反復では従来から VM が経路を再利用しており、割り当て量は変わらない。別の命令では経路のコピーが1回減った。一方、時間はばらつきが大きく、たとえば OpFieldRef / freshSite は変更前 1178〜2734 ns、変更後 1236〜2054 ns で、中央値は悪化した。VM 全体の高速化は確認できていない。この結果だけで全メンバーの事前構築を新たな TODO にする根拠はない。

この測定から、既存の TODO「declared field paths recompute type keys for transient typedefs」（[#1160](https://github.com/podhmo/minigo/pull/1160) 関連）を次の調査対象とした。変更後の追加実験で、同じ S の経路を一度引き、元の TypeDef と事前に作った `runtime.CloneUncached` の複製からそれぞれ `e.fieldPath` を繰り返した。元は約95 ns・0 B・0回、複製は約785 ns・104 B・4回（各10回の中央値、複製作成は計測外）。`typeIDOf` は同一の型を代表する記述子だけを memo に残すため、複製ではキーを組み立て直す。

#### 複製された TypeDef からの再取得

通常の構造体宣言では、パッケージパス・解析済みファイル・宣言位置をそのままフィールド経路のキーに使う。これらは `typeIDOfSlow` が文字列にしていた情報で、同じ宣言を指す複製間で共有できる。別の parse は別のファイルとして扱う。型引数、外側の型引数、alias などが絡む場合は従来どおり完全な TypeID を使う。複製ごとのメモは追加していない。

匿名のポインタ型 `*T` と `*pkg.T` も、すでに構築済みの index から型引数のない構造体宣言を確認できれば、その宣言のキーを使う。フィールド経路は T と同じで、ポインタの間接参照と nil 判定は VM に残る。キー生成のために新たなパッケージを読み込まない。

#1721 の `0a175662` と比較した。上記と同じ環境で `BenchmarkDeclaredFieldPath` の `first`、`hit`、`clone`、`pointerClone` を CPU 固定で交互に各8回実行した中央値。複製は元の宣言の検索後に一度作り、作成時間は含めない。

| 検索 | ns/op（前 → 後） | B/op（前 → 後） | allocs/op（前 → 後） |
|---|---:|---:|---:|
| 初回 | 1369 → 1345 | 824 → 840 | 13 → 13 |
| 元の S | 81 → 94 | 0 → 0 | 0 → 0 |
| S の複製 | 613 → 84 | 104 → 0 | 4 → 0 |
| *S の複製 | 583 → 108 | 96 → 0 | 4 → 0 |

初回はキーが大きくなる分だけ16 B増える。元の S からの再取得も中央値では13 ns遅くなった（変更前 64〜116 ns、変更後 68〜134 ns）。複製からの再取得ではキーを文字列に組み立てる処理と既存の型を intern 表で探す処理が不要になった。

実例には `minigo-usecasefuzz/realworld` が指定する oapi-codegen `43281d18` の `examples/petstore-expanded/strict/api` を使った。専用の HOME から `--src text/template,encoding/json` で同じ生成指示を変更前後交互に各3回実行し、全出力がネイティブ版とバイト単位で一致した。所要時間は変更前 14.07 / 13.41 / 13.17 秒、変更後 13.88 / 12.55 / 12.27 秒。測定値の幅が重なり、全体の短縮は判断できない。

時間計測とは別に、`Engine.fieldPath` から `typeIDOf` を呼び、`tidMemo` に入力の記述子がなく、同じ ID が別の記述子に intern されていた回数を数えた。変更前は 38,774 件中 1,008 件（`*T` が892件、`*pkg.T` が116件）。変更後は 38,774 件中0件で、ポインタ型の問い合わせ 1,270 件中 1,269 件が宣言キーを使った。ここでの0件はフィールド経路の検索に限った結果で、他の用途の TypeID 計算は変えていない。

変更前の CPU プロファイルでも `Engine.fieldPath` 全体が 0.39%（0.07 / 18.17 秒）だった。今回の実例では過去の約10%という負荷は再現せず、型引数付きの型にまで短縮処理を拡張する根拠は得られなかった。

### 4. OpGlobal を compile-time resolution plan にする

**現状**

`internal/vm/loop.go` の `OpGlobal` は site に記録された環境と世代が一致すれば、変数は `Cell.Prepare()` 後の現在値、それ以外は保存した値を読む。名前探索を行うのは初回、世代変更時、site がない場合や保存対象外の場合である。

`internal/vm/global_resolve.go` の `resolveGlobalKindMode` は合成された import 名、ファイルの import、package globals と index、package clause による補完、dot import、builtin の順に候補を調べる。dot import は別の環境の変更が見えないので保存しない。

**先に試す別案**

まず既存の `GlobalImportQualifier` が表す「セレクタの左辺である」という情報と、どの import を参照するかが確定した状態を区別する。後者の実験は、コンパイラが生成し、通常の識別子と衝突しない `.imp:` に限定できる。`internal/runtime/synthimports.go` では同じパスでもセッションごとに異なる参照を保持できる。発行時の参照が分かる場合に限り、その参照を命令から辿れるようにし、遅延評価の再コンパイル用の検索経路は残す。

通常の名前まで広げる前に、異なる環境で同じ chunk を使う場合に参照を取り違えないこと、未実行の import をロードしないことを確認する。環境に属する Cell や値を共有 chunk に固定しない。REPL の再宣言、`Env.Touch`、初期化中の定数解決は従来の経路に残す。合成名がほとんど実行されない、または初回の解決費が小さければ、命令形式の変更は見送る。

### 5. signature typedef を intern する

**現状**

`internal/runtime/typedef.go:903-938` の `SigMemo` は interface method と concrete method の pair を memo する。コメントにあるとおり、毎回の compare は typedef shell allocation と signature walk を伴う。実際 `sigIdentical` は呼ぶたびに `TypeDef{Kind: KindFunc, ...}` を2つ組み立てる。

**正規化の方向**

まず同じ Function が何種類の相手と比較されるかを測る。組み合わせが固定なら既存の memo で十分。相手が多い場合は、解決済みの署名を intern する前に、Function ごとに比較用の TypeDef だけを用意し、比較は従来の resolver に任せる案を試せる。宣言のない片側を名前だけで認める `SigIdentical` と、厳密な型比較では結果が異なる。この判定を単一の ID 比較に置換しない。

さらに構造比較が支配的な場合の拡張案は次の通り。

- method declaration の `*ast.FuncType` から canonical な func TypeDef を一度だけ作る
- interface flattening / method set 構築時にその typedef を保持する
- `SigIdentical` は interned typedef同士の TypeID / canonical descriptor比較を先に行い、unresolved parts だけ従来の structural compare に落とす

**期待効果**

- 署名の準備を Function ごとにまとめられる。比較するペア数は変わらない
- typedef shell の再生成を減らせる
- interface satisfaction、reflect facade、constraint checking で signature identity を共有しやすくなる

**注意点**

- binds / file / package context が signature identity に入る。単純に AST pointerでinternするとgeneric instantiationを潰す。
- declared signatureがない host shim は別カテゴリとして扱う必要がある。

### 6. generic constraint の spelling を canonical TypeRef / TypeID に寄せる

**現状**

`internal/vm/assert.go:201-253` の `typeExprName` は近似と明記されていて、struct/interface/func の内容を潰す。それが `internal/vm/generic.go:1560-1647` の constraint type element 判定で使われている。一部の composite では `runtime.TypSpelling` に逃げているので、正規化が場所によって二重に存在する。

**正規化の方向**

まず `satisfiesTypeElem` の複合型に限り、制約側のファイル・パッケージ・束縛を使って比較する処理を切り出す。結果は一致・不一致・未決定の三つに分け、必要な情報が欠けた場合に限って現行の近似判定に戻す。現状は完全な spelling で一致しなかった後にも近似判定へ進む分岐があるため、結果の変化は個別に Go の判定と照合する。

たとえば `type N int` と `type S []N` を用意すると、S は `~[]N` を満たし、`[]N` と `~[]int` を満たさない。前者では S の外側だけを剥がし、要素 N を保持する。これが型引数の TypeID をそのまま比較できない理由である。

- `~[]E` で E が未推論なら、今の `mentionsUnbound` と `compositeKindMatches` による暫定判定を維持する。推論前の結果を確定情報として保存しない。
- `~chan N` と `~<-chan N` は方向を区別する。現行の `underlyingShape` では方向が落ちるため、チャネル専用の比較を残す。
- `instTypeKey` が必要とするのは名前付き制約の版であり、制約を満たすかどうかの答えとは別に扱う。

### 7. host reflect.Type → typedef の関係を binding metadata として登録する

**現状**

`minigo.go:597-654` の `hostTwin` は、通常の package path lookupで見つからない場合に bound packages を総当たりし、`hostTwinBox` で typedef を探す。コメントには miss だけがここへ来るとあるが、構造としては「bind 時に分かっている関係」を query 時に再発見している。

**正規化の方向**

bind / install / source package materialize の時点で、canonical な reflect.Type identity → typedef の registration を作る。

- `HostIdent`
- `HostScalar` の payload type
- `HostNew` の represented type（proxy mapping後）
- pointer carrier と element typeの関係

これは query cache ではなく、host binding が本来持つ relation を正規化して保持する形である。re-Bind ordering は既存の `bindSeq` / `bindInternSeq` に乗せられる。

**期待効果**

- 全 package scan を避けられる
- host/source/bound の twin 解決を intern table と同じ方向に寄せられる
- `HostNamedIs` のような残余比較を減らせる

**注意点**

- source packageは import 済みでないと typedef を load してはいけない。登録も lazy binding の範囲に限定する必要がある。
- 同じ reflect.Type に対し source decl と bound typedef が競合する場合の優先順位を明確にする。

### 8. host type descriptor を一つに束ねる

**現状**

host type まわりの正規化は既にいくつかあるが、バラバラである。

- `internal/hostbridge/valueof.go` の nil host typedef / nil value
- `internal/hostbridge/hostseq.go` の weak typedef keyによる host shape cache
- `internal/minireflect` の RType intern
- `hostTwin`

これらは全部「host reflect.Type と script TypeDef の対応」を別々の単位で扱っている。

**正規化の方向**

`reflect.Type` ごとの canonical `HostTypeDesc` を考える。

- represented reflect.Type
- canonical typedef（あれば）
- nil representation
- host shape
- RType facade
- proxy/public type mapping

一つの descriptor に束ねると、weak cacheや個別sync.Mapを増やさずに責務を整理できる。

**注意点**

- typedef は session-scoped、reflect.Type は process-global なので、descriptorをそのまま global共有はできない。共有できるのは reflect.Type identityとhost metadataだけで、typedef resolveはsessionごとの layerに分ける必要がある。

### 9. path/file identity を PackageLocation として正規化する

**現状**

path まわりは `internal/pathspelling` に kernel orderを壊さない utilities がある一方、`filepath.Abs` / `EvalSymlinks` / `Clean` / `ToSlash` の呼び出しは `resolve`、`testrun`、`source`、`cmd` に散っている。`ParseCache` は path string key、`ScanRepo` は symlink resolved root、`LocateFiles` は symlinkのspelled pathを残す、と用途ごとの表現が違う。

これは単純な cache miss問題ではなく、「表示用spelling」「kernel解決後identity」「module/import identity」が同じ string に混ざっている問題である。

**正規化の方向**

`PackageLocation` / `FileRef` のような小さな構造体に分ける。

- display/spelled path
- absolute path
- resolved real path（必要な場合だけ）
- synthetic import path
- module root / module path

**期待効果**

- cache keyに何を使っているかが明確になる
- symlink semanticsを局所的な知識ではなく型で追える

**注意点**

- `go run` の semantics と AllowedRoots の security boundary があるので、「常に real path に正規化」は誤り。低優先だが、整理価値はある。

### 10. LocalScopes を parse/index artifact に寄せる

**現状**

`syntax.NewLocalScopes` は AST だけから作れる derived artifact だが、vet、inspect、compile initorder がそれぞれ必要時に作る。compile initorder内では fileごとにmemoしている。

**正規化の方向**

immutable parse artifactとして index build時に1回作るか、`syntax.File` または package index側の canonical derived dataとして共有する。

**期待効果**

- 同じAST walkの重複を減らせる
- inspect/vet/compileで local-name semanticsを揃えやすい

**注意点**

- 計算量は型まわりほど大きくない可能性が高い。効果は整理寄り。

### 11. untyped constant の contextual typing を compile 側へ寄せる

**現状**

`runtime.UConst` は arbitrary precision を保つ必要がある一方、`UConstMemo` は「chunk constantを実行のたびに型へ適応する」ための1-entry memoである。variadic pack、comparison、conversion で使われている。

**正規化の方向**

staticにexpected typeが分かる位置では、compile時に typed constant か explicit conversion をemitする。動的contextが必要なものだけ UConst のまま残す。

**期待効果**

- memo hit/missではなく、そもそも変換しないコードを増やせる

**注意点**

- Goのuntyped constant semanticsはcontext依存で、shiftやinterface代入の扱いが難しい。大掛かりな型推論を入れる話になるので、これは低優先。まずは hot pathの典型的な `...T` と宣言型付き代入だけに限定するのがよい。

## 非候補・そのままでよさそうなもの

- `internal/testrun/cache.go` の test result cache は、input stateを記録して再検証する設計であり、正規化で置き換える性質のものではない。
- `internal/source/parsecache.go` の parse/index cache は immutable artifactの共有なので方向は妥当。ただし path/file identity の正規化（候補9）でkey設計は改善できる。
- dot import、REPL、ScriptMethoderのように本当に動的な解決は cache/normalization で消せない。静的に決まる部分だけを plan/shape に分離するのが筋。

## 実装の採否をどう決めるか

| 変更 | 既存の確認先 | 追加で確かめること |
|---|---|---|
| 束縛の共通化 | `TestInstKeyTypeID`、`TestInstantiateSite` | 入力順を反転した複数の束縛、途中に識別不能な型がある場合に、旧実装とキーおよび生成可否が一致する |
| 制約の比較 | `TestConstraintRejects`、`TestReplRedeclaredConstraint` | 上記の N と S、方向付きチャネル、E の推論前後を分けて判定する |
| フィールド経路 | `TestFieldPathsOfKeyed`、`TestSelectSiteCache` | 返却したスライスの変更が他の利用者に漏れず、未使用の import の読み込みも増えない |
| host の探索 | `TestHostDefinedTypePromotedMethods`、`TestNilHostPtrEmbed` | 同名の直接宣言と昇格、値とポインタ、再帰的な埋め込みを分けて比較する |
| 大域名解決 | `TestGlobalSiteCache`、`TestREPLGlobalSiteCache` | 再宣言、別セッションの同一パス、未実行の import で挙動を維持する |

性能を目的にする場合は、同じ site を繰り返す負荷と、同じ型や名前を多数の site から一度ずつ使う負荷を分ける。前者は既存のヒット経路、後者は正規化の構築費と共有効果を測る。初回の時間、割り当て量、実行後にも保持するメモリを比較し、短いスクリプトでの負担も記録する。

たとえば `internal/vm` の `BenchmarkGlobalSite` はヒットと単一変数の直接解決を別々に測る。実プログラムで世代が変わる頻度や dot import の割合は分からない。代表的な実行で解決経路ごとの回数と時間を測り、全体に占める割合が小さければ現状を維持する。
