# minigo アーキテクチャ

minigo は Go ソースコードを**インタプリタ実行**するためのバイトコード VM です。
v1 (`minigo/`) が AST ツリーウォーカーだったのに対し、v2 は AST → バイトコード → スタックマシンという構成です。
設計の軸は **遅延性（laziness）** と **ホストへの埋め込みやすさ** の2つです。

- `go/packages` / `go/types` / `go list` は使わない（AGENTS.md の禁止事項でもある）。パッケージ解決は自前の `resolve` 層が行う。
- パッケージは「locate → parse → index」までを先に済ませ、宣言の**具体化（materialize）と初期化（init 実行）は需要駆動**。`p.Member("F")` で初めて `F` がコンパイルされ、import 先のパッケージは `OpGlobal`/`OpSelect` が触れた瞬間にロードされる。
- ホスト拡張は2系統: `Bind`（実 Go 値を import path に紐付け）と `RegisterSpecial`（呼び出しを AST quoted でハンドラに横取りさせる特殊フォーム）。

## パッケージ層

依存は一方向（下は上を知らない）:

```
cmd/minigo          CLI: run / test / repl / vet / gen-intrinsics
x/testkit          Go 埋め込み用の test runner facade（internal/testrun 経由）
repl               REPL フロントエンド: セッション (`REPL`) + 補完 — Engine 内部は internal/replhooks 経由
minigo (engine)    ファサード: Engine/Session, Bind/RegisterSpecial, Vet, WrapFunc（内部実装は internal/* へ）
  ├─ host           ホスト向け stub パッケージ（panic("minigo intrinsic") 本体）
  ├─ vm             フレーム + 命令ディスパッチ + イテレータ駆動
  │   ├─ bytecode   Op 列（80+種）と Chunk{NLocals, NParams, Consts}
  │   ├─ index      index.Build: 宣言だけ記録、評価しない
  │   └─ runtime    Value(=any), Cell, TypeDef, Package, Iterator, SpecialContext
  ├─ resolve        Resolver インターフェイス + GoScanResolver（ディレクトリ走査）
  └─ syntax         ParseFile → *File{AST, Imports}（import 表はファイルスコープ）

internal/             ※ 2026-11 の rearchitecture で増えた層（判断記録: docs/sketch/ja/rearchitecture-decisions.md）
  ├─ compile        AST → bytecode.Chunk（スコープを slot に解決）
  ├─ builtin        len/append/make など predeclared builtin の実装
  ├─ minireflect    script の reflect facade の実装
  ├─ source         パース/ index キャッシュ、embed builtin、semantics.Source アダプタ
  ├─ execution      ライフサイクル状態機械: IndexGate（index 完了通知）、Init（一度きりの init）、
  │                 Intern（TypeID → TypeDef の Session 内 intern 表）、Registry
  ├─ typedef        TypeID の計算と host/source 間の dispatch 経路（respath など）
  ├─ semantics      宣言レベルの型質問 API（TypeDeclOf/FieldPathOf）— index だけから答える
  ├─ hostbridge     ホスト値 ↔ runtime 値の変換、host twin の fallback helper
  ├─ bind           Pending（登録済み未 install の bound パッケージ管理）など bind 周辺の仕組み
  ├─ stdlib         internal/stdlib/<path> ごとの遅延 Install + genbind 生成エントリ
  ├─ testrun        minigo test / x/testkit の探索・実行・report エンジン
  ├─ process        1 Call にぶら下がる goroutine 群、deadlock 検出、host channel liveness
  ├─ vet            minigo vet の未登録 stub 呼出検出
  ├─ archcheck      import グラフ・banned call・ファイルサイズ ratchet の検査（make archcheck）
  ├─ assetaudit     共有資産のフィールド許可リスト検査（実行状態が共有物に混入したら落とす）
  ├─ spike          minigo_spike build tag 付きの再アーキテクチャ計測 counter（通常は no-op）
  ├─ cmd            internal/cmd/<tool> 配下の archcheck/simcheck/genbind/genifaces など内部ツール
  └─ replhooks      REPL が Engine 内部に触れるためのフック
```

## 実行の流れ

```
minigo run ./app --entry F
    resolve.LocateDir("./app") → PackageMeta{Dir, GoFiles}
    syntax.ParseFile × N → []*syntax.File
    index.Build → p.Index（宣言の位置だけ、評価なし）
    materialize(pkg, decl) → *runtime.Function → vm.Call
        （既定では value/call 境界で EnsureReady。LazyInit では型・関数の
          問い合わせは init なしで済ませ、var/const の値や実行が要求する）
        ... OpGlobal("pkg.Sym") → ImportRef.Materialize → 相手パッケージを
            まるごと同じパイプラインでロード
        ... OpSpecialCall → 登録済みハンドラに QuotedCall を渡す
```

重要なのは**エントリ以降は全部 need-driven** という点です。`import` 文はロードを引き起こさず、`pkg.Sym` を実際に触れる命令が走った瞬間に相手がロード・初期化されます。

## 所有権とキャッシュ

ソース由来の定義は共有し、実行が作る状態は Session が所有します。この境界が、並行実行・ソース編集・`NewSession` の semantics を支える基盤です。

| 所有者 | 持つもの | 共有の規則 |
|---|---|---|
| Engine のソース管理 | resolver、build context、FileSet、ソース版、`ParseCache`、`IndexCache` | 同じ条件・同じソース版なら Session 間で共有 |
| `PackageImage` | 宣言、AST、import spec、宣言位置、言語バージョン | 公開後は不変。Session 間で共有 |
| Session | `PackageInstance` の表、実行時の型と関数、Session 依存キャッシュ | 他の Session に渡さない |
| `PackageInstance` | globals、初期化状態、実行時の `ImportRef`、materialize した値 | 所有する Session だけが使う |
| Process / VM / Frame | 1 回の実行、goroutine、frame、defer | 実行主体の中だけで使う |

`PackageImage` には、初期化結果、グローバルの `Cell`、実行可能な `Function`、Session 内で intern された `TypeDef`、host を捕捉するクロージャ、解決結果を持つ `ImportRef` を入れてはいけません。`ParseCache` / `IndexCache` は同じソース版への参照を再利用するだけで、ファイルを編集したら新しい AST/index を発行し、旧 Session が保持している版は書き換えません。`internal/assetaudit` は実行状態が共有資産に混入した場合を検査し、`internal/archcheck` は import 境界と禁止呼び出しをラチェットで強制します。

## runtime 層の核

`runtime.Value` は `any` のエイリアスです。VM 内の具体的な値型:

| 型 | 意味 |
|---|---|
| `int64`/`float64`/`string`/`bool`/`Nil` | スカラー（ボックス化しない） |
| `*Cell` | 変数。`Elem` に値、`Typ` に宣言型タグ（再代入で coerce） |
| `*Struct`/`*Slice`/`*Map`/`*Chan` | 複合値。`Def`/`Typ` に宣言型タグ |
| `*Named{Typ, V}` | 宣言済み named basic のラッパー（`var c Celsius` のタグ） |
| `*TypeDef{Kind, Spec, Anon, Pkg, File, ...}` | 型。`Anon`/`Pkg`/`File` は要素型の遅延解決用 |
| `*Function`/`*Closure`/`*BoundMethod`/`*BuiltinFunc` | 呼び出し可能値 |
| `*GoValue{V}` | ホスト Go 値の箱（メソッドセットは reflect で見える） |
| `*TypedNil`/`*IfaceNil` | 型付き nil（`*Struct` の nil など）と interface nil |
| `*Iterator{Kind, ...}` | `range` 状態。Kind: `'s'` slice/array / `'m'` map / `'c'` chan / `'i'` int / `'x'` string / `'f'` func / `'h'` host map/slice/array |
| `*Package`/`*ImportRef`/`*SymbolID` | パッケージ値、遅延 import、シンボル識別子 |

`Package` の状態は `Parsed / Indexed / Initializing / Ready / Failed` です。source package は通常 `Parsed → Indexed → Initializing → Ready`、host-bound package は `Parsed → Ready` の shortcut を取ります。`Failed` は load/init 失敗を表し、init 失敗は absorbing です（状態機械は `spec/lazypkg.qnt` の写し）。**`Index` は評価しない** — `index.Build` は宣言の位置と種別を記録するだけです。状態遷移は `runtime/package_lifecycle.go` にあり、`internal/execution` の `IndexGate`（index 完了の公開・待機）が `Package.MarkIndexed`/`FinishIndexing`/`WaitIndexed` を、`Init`（一度きりの init 実行、panic→error 記録）が `Package.EnsureReady` を支えます。

**init タイミング**（`InitMode`）:

- 共通: `Package`/`index.Build` だけでは初期化しない。type-only の問い合わせ（`var t depb.T`、`pkg.Member("T")`）はどちらの mode でも初期化しない。ホスト側の const メンバ参照は、可能なら var spec と `init()` を除いた const-only initializer で束縛する。
- `GoCompatibleInit`（既定）: 実行中のスクリプトが import 先の var/const/func に触れる、または関数を呼ぶ境界では `EnsureReady` — `func init() { populate(table) }` 型の副作用も `a.Lookup()` の呼出しだけで走る（main → helper → a の間接連鎖でも同じ）。`(*runtime.Package).Member` のホスト側参照も func/var ではこの保証に従う。ただし検査用の `Engine.Member` は例外的に、未束縛の source 関数を初期化なしで materialize する。
- `LazyInit`（opt-in、ツール/quoting 向け）: FuncDecl/TypeDecl は init なしで materialize できる。var/const の値は引き続き value semantics に従うので、型名や関数シグネチャだけを読む用途向け。`SymOf(a.F)` のような「解決だけしたい」用途はこちら。
- blank import（`import _ "a"`）は親パッケージの `__init__` 冒頭で `EnsureReady` — 推移的に連鎖する。

つまり「計算表を init で構築するパッケージ」は、通常の `Run`/`Call` では追加の登録機構なしで動きます。エントリポイントから直接 init を起動したい場合はホスト側から `e.Package(ctx, path)` → `p.EnsureReady()`。

## コンパイラ（internal/compile/）

`compile` は AST を `*bytecode.Chunk` に落とす**トータル関数**です — 有効な Go 構文なら必ず出力を返し、未対応構文は `OpTrap`（実行時エラー）としてコンパイルする。名前解決はほぼ静的:

- ローカル/アップバリアブルは **slot 番号**に解決（`OpLocal A` / `OpUpval A`）。
- パッケージレベル名は `OpGlobal`（名前の const idx）で実行時解決 — import 表 → pkg env → builtins の順。
- 宣言型が見える場所（`var x T`、`func() T` の結果、パラメータ）には `typeExpr(t)` + `OpCoerce*` を emit して実行時の assignability チェックを埋め込む。
- `pkgAlias.Sym(...)` で import path が `e.specials` の `SymbolID` と一致すると `OpSpecialCall` に変換 — これが特殊フォーム。

## VM（vm/）

スタックマシン。frame は goroutine ごとの連続した値 arena の上に `(base, sp)` の窓を持ち、ローカルスロット、upvalue、命令位置、defer を管理します。命令ディスパッチは `v.loop` です。

- **ローカルスロット**: `locals []runtime.Value` は plain スロットに生の値、boxed スロットに `*localCell` を持つ。escape をコンパイル時に証明できたスロットだけを事前に box し、見落としや実行時にしか分からない参照は `localCell` が昇格して正しさを保つ。
- **呼び出し**: `v.call` — BuiltinFunc は `Fn(v,args)`、TypeDef は convert、`*Function` 系は `prepFrame` → `v.exec`。spread のない通常の `OpCall` はオペランド窓をそのまま渡せるが、spread/defer/go/host callback は寿命や形状のためにコピーを要する。`v.Call`（大文字）は境界で、スクリプトの `*Panic`/`*Trap` を Go エラーに戻す。
- **defer/recover**: `frame.defers` に登録、frame 解体時に `invokeDeferred`。deferred 呼び出しの型情報は登録時に解決して保存する（frame 解体後には呼び出し側のセルが残らないため）。BuiltinFunc の defer には sentinel frame を積んで `recover()` が検知できるようにしている。
- **ジャンプ**: `break`/`continue`/`goto`/`return` は `f.ip` の直接書き換え。`OpReturn` は `ip = len(code)`。
- **`f.boundLo/boundHi`**: range-over-func 用の実行区間制限（後述）。

## range-over-func（`iter.Seq`/`Seq2`）

コルーチンはありません。push モデルの生産者を pull モデルのループ内で駆動します:

- `newIterator` が `*Function`/`*Closure`/`*BoundMethod`/`*BuiltinFunc`、または func kind の host `*GoValue`（`bytes.SplitSeq` の返す `iter.Seq` など）を受けて `Iterator{Kind:'f', Fn}` を返す。
- 最初の `OpRangeNext` で `driveFuncIter` が生産者を **1回だけ** 呼ぶ。引数は `yield` BuiltinFunc。
- `yield` は引数をループ値として push → `f.ip = 本体先頭` → `runBounded`（`boundLo`/`boundHi` 内だけ `v.loop` を走らせる）で本体を実行。
- 本体が `top`（バックエッジ）に戻れば `yield` は `true`、それ以外（`break`/`goto`/`return`）では `false` + `it.Exited`。`false` の後に `yield` したら Go と同じパニック「range function continued iteration after yield returned false」。
- `OpRangeNext` は `f.ip` が `[top, end]` 内にある時だけ `end` にスナップ — ループ外へのジャンプ先を消さないため。

本体パニックは生産者フレームを普通に伝播するので defer/recover が Go 同様に働きます。

## 特殊フォーム（SpecialContext）

`RegisterSpecial(SymbolID{Path, Name}, handler)` で登録。コンパイラが呼び出し式を検知して `OpSpecialCall` にし、実行時はハンドラが `SpecialContext` を受けます:

| メソッド | 意味 |
|---|---|
| `ctx.Quote(expr)` | AST をソース文字列に戻す |
| `ctx.Eval(expr)` | 呼び出し側の環境で式を評価 |
| `ctx.Call(v, args)` | 値を呼び出す（関数なら実行） |
| `ctx.ResolveSymbol(expr)` | `pkg.Sym`/識別子を `SymbolID` に — **import 表だけ見るのでパッケージをロードしない** |
| `ctx.Resolve(expr)` | 値まで解決（locals → globals → import → `Member`、単一 decl のみ materialize） |
| `ctx.ResolveType(expr)` | 型式を `*TypeDef` に（`compile.typeExpr` と同じ形。`T[Args]` は instantiate） |

`QuotedCall` には呼び出し元の `Locals`/`Upvals`（名前→slot 写像）と `Call`（AST）が入るので、ハンドラは「呼び出し側のスコープを覗きながら評価」できる — convert-define の `define.Convert(...)` がこれで動きます。

## ホスト境界

- **`Bind(path, symbols)`**: 実パッケージを `map[string]runtime.Value` で登録（`State: Ready`、ソース不要）。stdlib の intrinsic（`fmt`/`strings`/`sort`/`os` 等）は `internal/stdlib/<path>` の `Install(r, env)` が `bind.Pending` 経由で**初回利用時に遅延構築**される（Session 生成時の一括 install ではない。エントリの約半分は `genbind` が index から生成した `// Code generated` テーブル）。明示的な `Bind` は既定テーブルより優先され、遅延 install が後から完了しても上書きされない。シンボルには素の Go 値も置ける: Go 関数は `WrapFunc("<pkg>.<sym>", fn)` で、それ以外は `ValueOf` で変換される（runtime 値はそのまま）。Go は実行時にパッケージのメンバを列挙できないので、使うシンボルだけを列挙するか、全 exported メンバの表を `gen-intrinsics` で生成する。宣言名が import path 末尾と違うパッケージは `BindAs(name)` を渡す（`gen-intrinsics` は自動で付ける）。
- **`host` パッケージ（`github.com/podhmo/minigo/host`）**: stub 本体が `panic("minigo intrinsic")`。エディタからは普通の Go パッケージに見え、実行時は intrinsic テーブルが横取りする。`WithHostPolicy` でシンボル単位の公開を制御できる。
- **`WrapFunc(name, fn)`**: 実 Go 関数を `*BuiltinFunc` にする reflect アダプタ（marshal-by-copy、末尾 `error` は呼出エラー、複数戻り値は `*Tuple`）。引数は assignable/convertible ならそのまま、`[]T`/`map[K]V` パラメータには `[]any`/`map[any]any` から要素ごと変換する。`gen-intrinsics` が生成する `install.go` が `e.Bind` にこれを並べる。
- **`ValueOf(x)`**: ホスト値を runtime 値に変換する marshal ヘルパー。注意点: `runtime.Value` は `any` エイリアスなので `case runtime.Value:` は全マッチしてしまう — 具象型を列挙する必要がある。

## 型システムの近似

`go/types` は使わないので、型情報は実行時の `*TypeDef` とタグで近似します:

- `TypeDef.Kind`: `KindStruct`/`KindNamedBasic`/`KindSlice`/`KindMap`/`KindFunc`/`KindInterface`/`KindAlias`/`KindChan`/`KindPointer`。
- `coerce(x, td)` は `var x T = v` 相当の assignability を検査 — `*Named`/`Struct.Def`/コンテナの `Typ` を「宣言タグ」として見て、named-to-named の誤代入を「cannot use X as Y」で trap。
- 無名複合型の要素は `Anon`/`Pkg`/`File` で遅延解決（`compile.typeExpr` と同じ形を `ResolveType` が再現する）。
- `internal/typedef` が **TypeID**（型の構造的キー）を計算し、Session 内の intern 表（`execution.Intern[TypeID, *TypeDef]`）が同じキーに同じ `*TypeDef` を返す — host が mint した typedef、インスタンス化コピー、bind/source 間の twin がここで一意化される。
- selector の埋め込み探索は `semantics.FieldPathOf` の結果（reflect の `Field.Index` 規約の index 列）を `(TypeID, name)` でメモ化して使う — 名前での再探索はしない。メソッド集合・充足判定も型ごとに一度だけ計算する（`MethodSetOf`/`MethodFuncsOf`）。
- ジェネリクスは `T[Args]` の明示インスタンス化 + 簡易推論（`inferBinds`）。制約 `~T`/union/comparable は概形の実装。インスタンスキャッシュのキーは `(関数宣言, []TypeID)`。

## 宣言質問 API（internal/semantics）

「宣言は何を綴っているか」という型推論の宣言側半分を、index だけから答えるサービス層（rearchitecture 計画の M2/M4 系）。`runtime`/`vm`/`compile` を import せず（archcheck が強制）、スクリプトを実行せず、`runtime.Value` も見ない — 答えは materialize 済みの型ではなく宣言が綴る AST。

- **`Service`** は `Source` インターフェイス（`Indexed` = 既存 index を覗くだけ、`Load` = index まで建てる）越しに読む。init を起動する手段は Source に存在しない。
- **`Result[T]`** は `Kind` で分類: `Found`（答えあり）/ `Missing`（パッケージにその名前の宣言がない）/ `Deferred`（未 index でポリシーが許さない — エラーではない）/ `Failed`（Err あり）。
- **`Policy`**: `IndexedOnly`（覗くだけ、ロードしない）/ `AllowIndex`（locate/parse/index まで許すが init は絶対に走らない）。
- クエリは今のところ2本: `TypeDeclOf(ctx, name, policy)`（名前 → 宣言された型式 `TypeRef{Expr, Ctx}`）と、`FieldPathOf(t, name, policy)`（埋め込みフィールドの BFS 探索。`Index` は reflect の `Field.Index` 規約。同一深度の複数候補は Go 同様 ambiguous で `Failed`）。
- **`internal/source.View`** が runtime の `ImportRef` を `Source` に適合させる — `Peek`/`IndexAtIndexed` 系の名を持ち、`Package.EnsureReady` はアダプタ上に存在しないので init には構造上到達できない。コンパイラの fact サイト等がここ経由で問い合わせる。

## ツール

| コマンド | 内容 |
|---|---|
| `minigo run <ref> [F]` / `minigo run file.go... [F]` | パッケージまたは named files の関数を実行（`minigo <ref> [F]` 短縮形） |
| `minigo test [dir]` | 内部 `*_test.go` の `TestXxx(*testing.T)` を発見して実行。go test 形の report、`-run`/`-count`/`-timeout`/`--isolate`/`--tagged` 等。Go 埋め込みからは `x/testkit.Run` |
| `minigo repl` | 持続セッション REPL。`:reset`/`:exit`。未完了入力行は `repl.IncompleteInput` で `.. ` 継続 |
| `minigo vet <ref> [--special path.Sym]...` | `panic("minigo intrinsic")` 本体を持つメンバへの未登録呼出を静的に報告（位置つき、検出時 exit 1） |
| `minigo gen-intrinsics -output <dir> <pkg>...` | `<path>/install.go` に `Bind` テーブル生成（関数→WrapFunc、var/const→ValueOf、型→合成 `*TypeDef`（KindNamedBasic＋仮想 Package）なので `var x pkg.T` でホスト値を型付き宣言できる。ジェネリックとメソッドはスキップ） |

## 既知の近似・限界（重要なもの）

- `go`/`select`/チャネルは host goroutine 上で best-effort に動くが、Go の並行性意味論の完全な再現ではない。典型スクリプトを動かすための近似であり、デッドロック検出や外部 callback の待機は `internal/process` の所有範囲。
- スクリプト→ホストの marshal は値コピー（`*Struct` 等を直接書き換える intrinsic は自前で書く）。
- ホストの `any` 引数（text/template の `Execute` など）にはスクリプトで宣言した型が渡らない（reflect では型を作れない）。基本型・束縛済みホスト型とそれらのスライス/配列/マップは Go の型のまま渡るが、`type N int` は `int`、スクリプト構造体はフィールド/メソッドの map になる。詳細は README の "Currently unsupported" を参照。
- 名前解決は実行時 — 綴りミスのグローバルは実行時 trap（位置情報つき）。

## テストと開発

- blackbox test は `integrationtest` package、whitebox test は root の `minigo` package に置く。
- `newEngine(t)` = `minigo.NewEngine("..")`、`run(t, e, "../testdata/<dir>", "Fn", args...)` が共通ハーネス。
- 機能テストは `testdata/features/main.go` に関数を追加して `TestFeatures` の表に載せる。
- 特殊フォームは `testdata/special` + `e.Bind("example.com/dsl", ...)` + `e.RegisterSpecial(...)` で検証。
- 変更後は `make format`（goimports）、`make lint`、`make test` が必須（AGENTS.md）。差分検証には `make test-spike`、`make test-race`、`make difffuzz`、`make tmpltests` 系もある。

設計の背景と各ラウンドの決定事項は `docs/sketch/plan-minigo-vm.md`（英語、Round-N notes）を参照。
