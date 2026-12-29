# minigo エンジン利用ガイド（ホスト側 Go API）

`minigo` パッケージ（リポジトリルート）が Go 側からスクリプトを動かすための API。`inspect` などのスクリプト向け intrinsic の案内は [inspect-api.md](inspect-api.md) を参照。このドキュメントは「エンジンの作り方・読み込み方・呼び出し方」の使い分けをまとめたもの。各関数の正確な契約は `minigo.go`、`member.go`、`replace.go` の doc コメントが正本。

## エンジンの構築

```go
e := minigo.NewEngine(startDir, opts...)
```

`startDir` から親方向に `go.mod`/`go.work` を探し、見つかったモジュール文脈で import path を解決する。このモジュール文脈はエンジン生成時に固定される。Option はすべて `With*` 形式。

| Option | 効果 | 使う場面 |
|---|---|---|
| `WithBuildConfig(cfg)` | GOOS/GOARCH/build tags を指定 | クロスコンパイル相当のファイル選択 |
| `WithInitMode(m)` | パッケージ初期化のタイミング | `LazyInit` = 型・関数シグネチャの問い合わせでは var/init の副作用を走らせないツール向け（default は `GoCompatibleInit`） |
| `WithPackageModes(map)` | import path ごとの応答方式 | `ModeSource` = bound 登録があってもソース解釈を強制、`ModeDeny` = import を明確に失敗させる、未指定は `ModeAuto`（bound 優先→source フォールバック） |
| `WithAllowedRoots(roots...)` | resolver とスクリプトのファイルアクセスを roots 内に制限 | サンドボックス化。roots 外へ出る host capability（環境変数・argv・os/exec 等）は外れる |
| `WithHostPolicy(allow)` | bound ホストシンボルの可視性フィルタ | スクリプトに見せたくない stdlib 機能の遮断 |
| `WithOutput(w)` | print/println/fmt.Print 系の出力先。`TaskOutputWriter` なら既知の caller task 付きで受け取る | 既定は `io.Discard` なので、出力を見たい埋め込みでは必須 |
| `WithArgs(argv)` | スクリプトから見える `os.Args` | nil ならホストプロセスの argv |
| `WithWorkingDir(dir)` | エンジンの仮想 cwd を上書き | ホストプロセスは chdir せず、script の os/path/filepath 系だけに効かせる |

`WithPackageModes` が「bound と source の境界をオプションで切る」機能（`ModeSource`/`ModeDeny`）。inspect 側にも `BoundOf`/`SourceOf` として露出している。

診断・検査用の Option は別系統。

| Option / helper | 効果 |
|---|---|
| `WithStrictLazyCompile()` | コンパイル時の宣言質問を IndexedOnly にし、未解決の事実を実行時解決へ回す strict lazy モード |
| `NewScriptProfiler(period)` + `WithScriptProfiler(p)` | スクリプト関数・行単位の pprof プロファイルを採る |
| `WithBytecodeVerify()` | コンパイルした chunk を bytecode verifier にかけるデバッグモード |
| `WithAssetAudit()` | `Call` 前に共有 AST/index の fingerprint を検査する重い監査モード |

## パッケージの読み込み（ref の3形態と境界）

`e.Package(ctx, ref)` は ref の形で自動 dispatch する。`Package` 自体は locate/parse/index までで、初期化はしない。

| ref の形 | 行き先 | 境界 |
|---|---|---|
| import path (`"strings"`, `"github.com/x/y"`) | `loadPath` — **bound 登録があればそれ優先**、なければソース解釈 | bound 側は index を持たない（inspect では `Kind "host"` 擬似 decl） |
| dir (`"./app"`, `"/abs/dir"`, `"."`) | `loadDir` → `LocateDir` | **実パッケージ**: sibling `.go` 全部、build constraints（`//go:build`・`_GOOS` サフィックス）適用、`byDir` キャッシュ |
| `.go` ファイル (`"main.go"`) | `loadDir` → `LocateDir` → `locateFile` | **単一ファイルパッケージ**: sibling は読まない、build constraint は無視（`//go:build ignore` の DSL ファイルが動く）。import path は合成名 `"<file>"+abs` で他から import できない |

つまり「dir を渡すか file を渡すか」で**同じディレクトリでも中身が変わる** — `"./app"` ならパッケージ全体（constraint で除外されるファイルは見えない）、`"./app/main.go"` ならそのファイルだけ（constraint 無視）。

dir ref が nested module に入り込む場合は、親モジュールの文脈で誤って解釈しないように拒否される。その場合は nested module 内でエンジン/CLIを起動する。名前付き `.go` ファイルは `go run file.go` と同じく現在のモジュール文脈の command-line-arguments package として扱う。

### 中間形と補助ローダー

| 関数 | 何を返すか | 使い分け |
|---|---|---|
| `LoadFile(ctx, file)` | 単一ファイルパッケージ。`Package` の `.go` 経路と同じ形だが `files` キャッシュを使う別オブジェクトになりうる | `RunFile` の中身。明示の単一ファイルロード |
| `LoadDirScope(ctx, file)` | 指定ファイル + **同一 package 名の sibling** で作る dir-scope パッケージ | `//go:build` constraint は無視するが、`_test.go`・`_GOOS` サフィックス・`.`/`_` 始まりなどの filename ベースの除外は残る。キャッシュされない（毎回 index し直し） |
| `SourceOf(ctx, path)` | bound シャドウを迂回してソースだけ index。bound でなければ通常のソースロード | bound pkg が index なしで詰まるとき。private cache（`srcs`）なので実 import の応答を侵さない。`ModeDeny` は import を止めるが、ソースを読む `SourceOf` は止めない |
| `BoundOf(path)` | bound 登録パッケージのみ（なければ nil） | bound 判定 |
| `BoundPackages()` / `BoundSymbols(path)` | bound 一覧 / その path のシンボル名 | デバッグ・ポリシー確認 |

lenient 版（`loadDirLenient`/`loadFileLenient`/`loadPathLenient`）は `inspect.DirOf`/`FileOf`/`PackageOf` の裏側専用 — redeclare エラーを緩めて壊れたソースも index するので、strict 側のキャッシュと混ざらないよう別キャッシュに入る。

## メンバを読む・差し替える

`Member(ctx, ref, name)` はメンバを実行せずに読む検査用入口。関数と型は package を初期化せず materialize する。var/const は package の value semantics に従う（const は const-only の束縛経路があり、var の読み出しは初期化を要求しうる）。Go の「使う前に import 先 package は初期化済み」という保証が必要なら `Call` を使う。

`ReplaceSourceFunc(ctx, ref, name, replacement)` は、source package が初期化される前に package-level 関数を差し替える。テスト用の fake、storybook の fixture、環境依存処理の置き換えに使う。

- 対象は non-generic な package-level source 関数。method、generic 関数、host-bound package は対象外。
- replacement は同シグネチャの package-level script 関数、Go func、または Go target を持つ `*runtime.BuiltinFunc`。
- script closure と local function 値は、capture した状態を session ごとに再 materialize できないので拒否される。
- Go func では predeclared basic な引数・結果の型が一致する必要がある。それ以外の source 型は `any` 境界になり、script 値は opaque に pass-through される。
- 登録は package の初期化・対象関数の materialize 前に行う。session には引き継がれ、script replacement は provenance から session ごとに作り直される。

## ホストパッケージと特殊フォームの登録

`Bind(path, symbols, opts...)` は実 Go 値を import path に紐付ける。stdlib の既定表は初回利用時に lazy install され、明示的な `Bind` は既定表より優先される。宣言名が import path の末尾と違うパッケージには `BindAs(name)` を渡す。Go 関数は `WrapFunc("<pkg>.<sym>", fn)`、それ以外の値は `ValueOf` で script 側の値に変換される（runtime 値はそのまま）。

`RegisterSpecial(SymbolID{Path, Name}, handler)` は、特定の package-qualified call を通常評価せず AST quoted で handler に渡す特殊フォームを登録する。`examples/convert-define` が代表例。

## 呼び出し方（Run/Call/EvalExpr）

| 関数 | 入力 | 使い分け |
|---|---|---|
| `Run(ctx, ref, fnName, args...)` | ref（上記3形態どれでも）+ 関数名。`fnName == ""` は `main` | **ワンショット実行**。最初に入った package を mainPkg として記録し、`runtime/debug.ReadBuildInfo` が答えられるようにする |
| `RunFiles(ctx, files, fnName, args...)` | `.go` ファイル列 | `go run a.go b.go` 相当。同一 dir・同一 package の named files を1つの command-line-arguments package として実行し、mainPkg を記録する |
| `RunFile(ctx, file, fnName, args...)` | `.go` ファイル | `LoadFile`+`Call`。ref dispatch を通さない明示の単一ファイル実行。`Run` と違って mainPkg は記録しない |
| `RunResult(ctx, ref, fnName, args...)` | 同 `Run` | 戻り値を `Result` で包んで `r.As(&dst)` でホスト側の型に取り出す（reflect 代入） |
| `Call(ctx, pkg, name, args...)` | ロード済み `*runtime.Package` + メンバ名 | **1 Call = 1 process = 1 根 VM**。呼び出し中に spawn された goroutine はこの process scope に join し、return で畳まれる。引数は snapshot として境界を渡る（`[]string`→`*runtime.Slice` 等、ホスト値への書き戻しは起きない）。戻り値は `runtime.Unwrap` 済み |
| `EvalExpr(ctx, pkg, file, expr)` | 生 AST 式 | REPL が式評価に使う低レイヤー入口 |

`Call` の使いどころは「同じパッケージから複数メンバを順に呼ぶ」「ロードと実行を分けたい」ケース。`Run` 系は ref 解決と mainPkg 記録を行う convenience。別 session が所有する package を `Call` に渡すと、状態の混線を防ぐために拒否される。

## spawn する/しない（`NewSession`）

```go
sess := e.NewSession()
```

**セッション = 同じ資産を共有するが、独立したロード状態を持つ Engine**。何が新しく何が引き継がれるか:

- 新規: パッケージキャッシュ（`pkgs`/`byDir`/`files`/lenient 系全部）、型 intern 表、`mainPkg`、lazy stdlib table、source replacement の session-local 実体
- 共有/継承: resolver、build config、FileSet、parse/index cache、`specials` registry、hostPolicy、pkgModes、出力先、cwd、args、bound package registry
- lazy install 前の stdlib path は、親の table をそのまま持ち込まず session 側で作り直す。table 内の builtin が親エンジンの cache/cwd を捕捉するのを防ぐため
- 親で明示 `Bind` した path は lazy stdlib table より優先して引き継ぐ。script replacement は provenance から session 内で再 materialize し、Go replacement は host 値として引き継ぐ

使い分け:

- **spawn する**: スクリプト実行でエンジン状態（index 済みパッケージ、globals、`mainPkg`）を汚したくないとき。REPL は1セッションを切って逐次入力を走らせる。複数タスクを直列に走らせるが互いのロード履歴を見せたくない場合も。
- **必ず spawn する**: 複数の goroutine から同時に呼ぶとき（HTTP サーバーなど）。1 つの Engine で `Call` を重ねる使い方は保証しない。パッケージ変数を共有するので、`sync.Pool` が別の `Call` の終了に巻き込まれて `process exited` で失敗したり、別の `Call` が持つ mutex を待つだけで deadlock と報告されたりする。goroutine ごとに `NewSession` を作り、package もその session から読み込む。
- **spawn しない**: 同じコンテキストで連続して使う通常ケース（`Run`/`Call` をそのまま連打）。`Call` 自体は毎回 VM/process を立てるので、**実行の分離は `Call` が既に担保**している — `NewSession` は実行ではなく**ロード状態**の分離。

紛らわしい点: `Call` の中でスクリプトが `go f()` した goroutine は「spawn」だが、これは VM 内 process scope の話で `NewSession` とは別レイヤー。

## Go からスクリプトテストを実行する

CLI の `minigo test` と同じ runner は `x/testkit` から埋め込める。

```go
err := testkit.Run(ctx, testkit.Options{
    Dir: ".",
    Out: os.Stdout,
    Tagged: "story",
    Setup: func(e *minigo.Engine) error {
        e.Bind("example.com/driver", nil)
        return e.ReplaceSourceFunc(ctx, ".", "message", func() string { return "replacement" })
    },
})
```

`Options.Setup` は target package の初期化前に1回だけ走るので、アプリケーション固有の host binding や source replacement を登録できる。`Isolate` を有効にすると各テストが forked session で走り、binding/replacement は session に引き継がれる。runner の互換範囲（内部 `*_test.go`、`TestXxx(*testing.T)`、未対応機能の loud error）は `minigo help test` が正本。

## ハマりどころ

- **`Package("./app/main.go")` で sibling が見えない** — `.go` 指定は単一ファイルパッケージ。sibling 込みなら `"./app"`（dir）か `LoadDirScope`。
- **`//go:build ignore` のファイルが `Package("./dir")` で見えない** — dir 経路は build constraint を適用する。意図的に見せたいなら `.go` 指定（`LoadFile`）か `LoadDirScope`。
- **dir ref が nested module で拒否される** — モジュール文脈は `NewEngine(startDir)` で固定される。`cd` するか、ホスト側では nested module 内を startDir にした別 Engine を作る。
- **bound パッケージを inspect すると index が nil** — `Package`/`PackageOf` は bound 優先。ソースが欲しければ `SourceOf`（エンジン側・スクリプト側同名）、恒久的にソース解釈させるなら `WithPackageModes(ModeSource)`。
- **型や関数を読んだだけで init が走ると思い込む** — 現在の境界では type query と `Engine.Member` の関数読み出しは lazy。const の参照も初期化しない（その定数のメソッドを呼べば初期化する）。実行時の var/func 利用や `Call` では Go 互換側の初期化が入る。ツール用途でさらに副作用を抑えたいときは `WithInitMode(LazyInit)`。
- **引数の型が合わない・戻り値の型が runtime 系** — `Call` は snapshot/`Unwrap` 済み。`RunResult.As` もある。手動で unwrap するなら `runtime.DeepUnwrap`/`runtime.ErrorOf`（#877）。
- **`mainPkg` が立たない** — mainPkg を記録するのは `Run`/`RunFiles`（`RunResult` 経由を含む）。`RunFile` と `Call` 直接呼び出しでは `runtime/debug` の build info は空。
- **script output が見えない** — 既定の出力先は `io.Discard`。`WithOutput` を忘れていないか確認する。

## 関連

- `minigo.go` — `Engine`/`Option`/`Run`/`Call`/`NewSession` の実体（各関数の doc コメントが契約の正本）
- `member.go` / `replace.go` — `Member` と `ReplaceSourceFunc`
- `x/testkit/` — `minigo test` の埋め込み API
- `resolve/` — `Resolver`/`LocateDir`/`LooksLikeDir`/`FileImportPrefix` の ref→パッケージ解決
- `docs/ja/inspect-api.md` — スクリプト側 `github.com/podhmo/minigo/inspect` の使い分け
- `docs/ja/minigo-architecture.md` — Engine が載るパッケージ層の全体像
