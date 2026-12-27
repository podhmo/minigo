# 正規化で効かせられそうな箇所の調査

- status: `survey`
- date: 2026-12-28
- scope: `main` (67cfeeea) のコードリーディング。ベンチマークやプロファイルは今回取っていない。

## 要約

安直にキャッシュを足すより先に、**正規化された identity / shape / resolution plan を作る**と効きそうな箇所はある。特に大きいのは型 identity である。現在は TypeID intern という正しい方向の仕組みがありながら、用途ごとに別の type spelling / key 生成が残っていて、その隙間を per-site cache や pairwise memo が埋めている。

優先度高と見たのは次の5件。

1. **型 identity の正規化を finish する** — `TypeID` / intern 表へ寄せ、parallel な key 生成を減らす
2. **host member metadata を reflect.Type ごとの canonical shape にする** — selector site cache の前段を作る
3. **script member shape を TypeDef/type version の canonical shape にする** — field/member resolution の per-site 複製を減らす
4. **OpGlobal を compile-time resolution plan にする** — 名前解釈を実行時に毎回やり直さない
5. **signature typedef を intern する** — `SigMemo` の pairwise memo が肩代わりしている状態を減らす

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

一方で、最近入った per-site cache 群は効果があったとしても、本来欲しい正規形が欠けていることの症状にも見える。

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

`writeTypeKey` 系は現状 production から参照されておらず、新しい `TypeID` ベースの `Engine.instKey` 側へ移行済みに見える。つまり移行の残骸がある。問題は性能だけでなく、「どれが正の identity か」が読み手に伝わらないことである。

## 候補

### 1. 型 identity の正規化を finish する【高】

**現状**

`typeid.go` は TypeID を canonical string として作り、session ごとの intern 表で TypeDef を束ねる。一方で、`internal/vm/assert.go:1438-1469` の `sameTypedef` は intern 後でも pointer/key が合わない場合に `tdName` による spelling 比較へ落ちる。その `tdName` は `typeExprName` を使い、`struct{}` / `func()` / `interface{}` を潰す lossy な表現なので、呼び側は `lossySpelling` で補強している。

また、minireflect は `keyOf` で独自の canonical key を作り、compile は `namedTypID` で `*ast.TypeSpec` と文字列を混ぜた identity を作る。どれも個別には理由があるが、型 identity の正規形が途中までしか浸透していないように見える。

**正規化の方向**

- TypeDef を作る境界で intern するか、少なくとも TypeID を必ず持たせる。比較時に初めて正規化するのではなく、生成点で canonical descriptor に寄せる。
- `minireflect.Env.keyOf`、compile の `namedTypID`、constraint の `typeExprName` が必要とする概念を TypeID / semantics.TypeRef のどちらに載せるか決める。
- legacy `InstKey` / `AppendTypeKey` / `writeTypeKey` は production 参照がないなら削除し、identity の正を TypeID 側に一本化する。
- `sameTypedef` の lossy fallback は、intern できない TypeDef が残る限り必要だが、目標としては fallback 自体を消すか、明確に「未正規化入力専用」と分けたい。

**期待効果**

- pairwise / per-site memo に頼る前に、pointer equality か TypeID equality で済む領域が増える
- lossy spelling に由来する保守的すぎる判定・誤判定の余地を減らせる
- 型 identity を巡る設計の説明可能性が上がる

**注意点**

- source version（再 parse）と REPL redeclaration の意味論は TypeID に既に織り込まれているので、単純に reflect.Type や package+name へ潰すのは逆方向である。
- function-local type、outer type args、host proxy carrier は落とし穴が多い。一括移行ではなく、まず key 生成系の対応表を作る方がよい。

### 2. host member metadata を reflect.Type ごとの canonical shape にする【高】

**現状**

host selector は `internal/vm/selectsite.go:24-49` の `selectSlot` に type-level resolution を入れ、`internal/vm/composite.go:430-540` では host method の `reflect.Method.Index` を site ごとに覚える。コメントにあるとおり host method set は static なので、これは正しい caching ではあるが、reflect.Type という本来 canonical な単位ではなく instruction site ごとに結果が複製される。

さらに `internal/hostbridge/members.go` の `HostMemberInner` / `HostMethodInner` / `HostPromotedMethodInner` は、field/method の promotion depth を調べるたびに reflect.Type を再帰的に歩く。ここで必要なのは query result cache ではなく、型ごとの member metadata である。

**正規化の方向**

`reflect.Type` から一度だけ canonical な `HostShape` を導出する。

- direct field: name → index path / depth / visibility
- declared/promoted method: name → method index / depth / receiver flavor
- ambiguous または absent の判定
- host type内部の embed 経路

`reflect.Type` は Go 側で interned なので、これを key にした shape table は「キャッシュ」というより host type の正規化済みメタデータに近い。site cache は残してもよいが、少なくとも site が覚える前の解決コストは type-level shape の参照だけになる。

**期待効果**

- `MethodByName` / embed walk / depth walk の重複を型単位で消せる
- selector cache の key design が単純になる
- `hostbridge/members.go` と `inspect/host_shape.go` に散らばる host promotion 判定を寄せられる可能性がある

**注意点**

- unexported field visibility は呼び出し側 package に依存するので、shape は「member existence/depth」と「visibility判定」を分ける必要がある。
- `ScriptMethoder` のような instance-scoped member は canonical shape に入れられない。

### 3. script member shape を TypeDef/type version の canonical shape にする【高】

**現状**

`structMember` の type-level answer は instruction site の `selectSlot` に入る。一方、declaration-level field path は `internal/source/fieldpath.go:73-129` の `FieldPaths` が `(TypeID, name)` の `sync.Map` に memo し、hit ごとに `[]int` を defensive copy している。

つまり、同じ「この型のこの名前はどこにあるか」という fact が、

- site cache
- FieldPaths memo
- TypeDef.Methods / iface caches
- host promotion walk

に分散している。

**正規化の方向**

TypeDef（または TypeID が指す type version）に対応する immutable な `MemberShape` を作る。

- direct field name → slot index
- promoted field name → canonical index path / ambiguity
- method name → function / receiver rule / depth
- interface-dispatched memberとhost memberの分類
- unexported member identity を package path込みで保持

`MemberShape` を immutable object にすれば、path slice の defensive copy は不要になる。少なくとも read-only な `[]int` を shared immutable として扱う契約にできる。site は `*MemberShape` への参照と lexical package の判定だけを見ればよい。

**期待効果**

- per-site cache が type-level shape の duplicate ではなく thin replay になる
- `FieldPaths` の無制限 `sync.Map` より ownership が明確になる
- selector、FieldRef、interface satisfaction、REPL completion が同じ shape を参照できる

**注意点**

- method set は REPL graft で変わり得るので、現行の `MethodSetEpoch` 相当の version は必要。immutable shape を versioned object として差し替える形にすると cache invalidation より分かりやすい。
- value-dependent resolution（interface に入った値、nil embed、promoted host field）は shape に確定できない。ここは残す。

### 4. OpGlobal を compile-time resolution plan にする【高〜中】

**現状**

compile  package のコメントどおり、global は lazy import を保つため `OpGlobal` に名前だけを emit し、runtime が `internal/vm/global_resolve.go:74-188` で毎回、file imports → package globals/index → package-clause fallback → dot imports → builtins の順に解釈する。最近の `globalSlot` は generation counter 付きでこの結果を per-site cache している。

lazy さを保つ必要はあるが、「名前をどの namespace で解釈するか」自体は多くの場合 compile-time に決まる。今は resolution の意味論そのものを毎回実行している。

**正規化の方向**

`OpGlobal` の operand を string name ではなく、lazy さを保った resolution plan にする。例えば次のような enum 付き operandである。

- direct import ref: 特定の `ImportRef` を materialize する
- package declaration: 特定の indexed decl を lazy materialize する
- package env cell: cell を取るだけ
- builtin: builtin name を引くだけ
- dynamic fallback: dot import・REPL・shadowingが絡むので runtime resolution

これは compile-time 解決であり、eager load ではない。materialization は従来どおり runtime に残せる。

**期待効果**

- `fileOf`、scope map lookup、dot import scan、builtin fallback を毎回なめなくて済む
- generation-based cache に頼らなくても、静的に決まる解釈は invalidation 不要になる
- compile の意図が bytecode 上で読みやすくなる

**注意点**

- REPL redeclaration、dot import、monkey patch、`Env.Touch` の意味論があるので全部を静的化はできない。dynamic fallback を残すことが前提。
- package index は build 後も遅延 materialize を保つ必要がある。plan は decl object を指すだけで値を作らないこと。

### 5. signature typedef を intern する【高〜中】

**現状**

`internal/runtime/typedef.go:903-938` の `SigMemo` は interface method と concrete method の pair を memo する。コメントにあるとおり、毎回の compare は typedef shell allocation と signature walk を伴う。実際 `sigIdentical` は呼ぶたびに `TypeDef{Kind: KindFunc, ...}` を2つ組み立てる。

これは pairwise memo が必要な代表例だが、本来は signature 自体を canonical type として扱えば、pair ではなく type identity の問題に落とせる。

**正規化の方向**

- method declaration の `*ast.FuncType` から canonical な func TypeDef を一度だけ作る
- interface flattening / method set 構築時にその typedef を保持する
- `SigIdentical` は interned typedef同士の TypeID / canonical descriptor比較を先に行い、unresolved parts だけ従来の structural compare に落とす

**期待効果**

- `(req, dyn)` ペア数ではなく型数に比例した正規化コストになる
- typedef shell の再生成を減らせる
- interface satisfaction、reflect facade、constraint checking で signature identity を共有しやすくなる

**注意点**

- binds / file / package context が signature identity に入る。単純に AST pointerでinternするとgeneric instantiationを潰す。
- declared signatureがない host shim は別カテゴリとして扱う必要がある。

### 6. generic constraint の spelling を canonical TypeRef / TypeID に寄せる【中】

**現状**

`internal/vm/assert.go:201-253` の `typeExprName` は近似と明記されていて、struct/interface/func の内容を潰す。それが `internal/vm/generic.go:1560-1647` の constraint type element 判定で使われている。一部の composite では `runtime.TypSpelling` に逃げているので、正規化が場所によって二重に存在する。

**正規化の方向**

constraint interface の typedef を resolve した時点で、type element を `semantics.TypeRef` または TypeID 付きの canonical form に変換して保持する。`~T`、union、unbound type param、channel direction などを spelling ではなく構造で見る。

**期待効果**

- constraint 判定の保守的な approximation を減らせる
- typeExprName という vm 独自の第2スペリング系を消せる
- cache key（`instTypeKey`）と実判定で同じ identity を使える

**注意点**

- unbound type param を含む要素は instantiate まで確定しない。canonical form は「未解決変数を含む式」を表現できる必要がある。

### 7. host reflect.Type → typedef の関係を binding metadata として登録する【中】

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

### 8. host type descriptor を一つに束ねる【中〜低】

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

### 9. path/file identity を PackageLocation として正規化する【低〜中】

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

### 10. LocalScopes を parse/index artifact に寄せる【低】

**現状**

`syntax.NewLocalScopes` は AST だけから作れる derived artifact だが、vet、inspect、compile initorder がそれぞれ必要時に作る。compile initorder内では fileごとにmemoしている。

**正規化の方向**

immutable parse artifactとして index build時に1回作るか、`syntax.File` または package index側の canonical derived dataとして共有する。

**期待効果**

- 同じAST walkの重複を減らせる
- inspect/vet/compileで local-name semanticsを揃えやすい

**注意点**

- 計算量は型まわりほど大きくない可能性が高い。効果は整理寄り。

### 11. untyped constant の contextual typing を compile 側へ寄せる【低〜中・要検証】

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

## 次にやるなら

1. まず型 identity の対応表を作る。`TypeID` / `TypeTag` / `TypSpelling` / `keyOf` / `namedTypID` / `typeExprName` / `writeTypeKey` が、named・anon composite・host・local・generic instantiationをどう正規化しているかを1表にする。
2. そのうえで、比較的小さく効果が高いのは **legacy `writeTypeKey` の削除 + constraint spellingの一本化** と見る。設計整理と correctness の両方に効く。
3. 性能寄りでやるなら **host member shape** か **OpGlobal resolution plan**。どちらも cache を消すというより、cacheが肩代わりしている解釈を canonical form に落とす方向。
