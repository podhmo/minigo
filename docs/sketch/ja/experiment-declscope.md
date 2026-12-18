# declscope を minigo に適用する + minigo 上で動かす実験

2026-12-13。対象は podhmo/minigo `aaeb4137`、ツールは [mpyw/declscope](https://github.com/mpyw/declscope) `eb9897a`（2026-12-10、v0.26.0 以降の HEAD）。比較対象の先行実験は [experiment-gosimilarity.md](./experiment-gosimilarity.md) と [experiment-gosimilarity-reverify.md](./experiment-gosimilarity-reverify.md)。

目的は gosimilarity と同じ形で3つ確認することである。

1. declscope を minigo コードベースに適用したとき、何が見えるか
2. declscope 本体を `minigo run` で実行できるか
3. パフォーマンスチューニングにつながる箇所があるか

## TL;DR

- **ネイティブ適用では「boundary 違反の大量検出」よりも、現行設計との相性の悪さが先に見えた**。既定では unexported 宣言がファイル単位の namespace に private になる。minigo の `compile` や `vm` は1つの抽象（compiler / VM / frame）を保守性と性能のために複数ファイルへ分けているので、メソッドや内部フィールドの相互参照がほぼすべて違反として出る。root module の102 package で 1,408 件、`-test=false` でも 1,338 件だった。
- それでも信号はある。例えば `vm/assert.go` の `sameTypeDef` / `tdName` / `typeExprName` のような汎用 helper が `binop`・`convert`・`generic` から広く使われている。これは「assert の private helper」ではなく shared utility か、置き場所が間違っている候補として読める。
- **`declscope shrink` はかなり有用だった**。internal package の exported declaration 123件について「package 外から使われていない」と報告した。nested module fixture の `go.mod` が壊れているため本来の run では fix が保留されるが、fixture を直した検証では 93件に unexport の fix が出た。boundary 編より先に shrink 編を見る価値がある。
- **declscope の解析コマンドは現状 minigo 上で動かない**。`skill list` のような解析を伴わないコマンドは動くが、解析は `go/packages` / `go/types` に依存する。外部 shim を重ねても、最終的に `go/types` package init の `cannot take address of topTypeSet` で止まる。ここは gosimilarity のような小さな依存 shim では乗り越えられない構造的な壁である。
- **パフォーマンス計測対象としては成立しなかった**。minigo 上では型検査の本体に到達しないため、gosimilarity のような VM プロファイルは取れない。ネイティブ側では analyzer の成本体は declscope 自身より `go/types` / parser にあり、declscope 固有のホットスポットは小さい。`shrink` は module-wide なだけあって重く、warm でも 3.4–5.4s、RSS 1.45–1.82GB だった。

## declscope の前提

declscope は類似度検出器ではなく、Go の flat package に「ファイル/namespace 単位の private」を導入する linter である。既定では exported declaration は shared、unexported declaration は宣言ファイルの namespace に private になる。`//declscope:shared`、`//declscope:private`、`//declscope:namespace`、`//declscope:core` で明示できる。

重要なのは、**ファイル分割そのものを所有権境界とみなす**ことである。gosimilarity が「似ている実装」を拾うのに対し、declscope は「このファイルの外から参照してよいか」を検査する。見えているものが違うので、1,408件をそのままバグや設計違反の数とは読めない。

## 1. minigo コードベースへの適用

### 1.1 survey の結果

root module で実行した。examples/ は nested module なので `./...` の対象外である。

```sh
cd /home/ubuntu/repos/minigo
/tmp/minigo-declscope/declscope-bin survey -format json ./...
```

| 条件 | package 数 | boundary |
|---|---:|---:|
| 既定 (`-test=true`) | 102 | 1,408 |
| `-test=false` | 92 | 1,338 |

テストを外しても 70件しか減らない。したがって大量検出の主因は test 同士の結合ではなく、production code のファイル間参照である。

上位 package は次の通り。

| package | boundary（既定） | 最大 crossing |
|---|---:|---|
| `github.com/podhmo/minigo/vm` | 424 | `loop → frame`（41 declarations） |
| `github.com/podhmo/minigo/internal/compile` | 250 | `gate → typehint`（24 declarations） |
| `github.com/podhmo/minigo/internal/hostbridge` | 125 | `callscopeRegistry → callscope`（20 declarations） |
| `github.com/podhmo/minigo` | 109 | `replhooks → minigo`（16 declarations） |
| `github.com/podhmo/minigo/internal/testrun/mtesting` | 73 | `flagset → flag`（23 declarations） |
| `github.com/podhmo/minigo/internal/stdlib/json` | 71 | `encode → json`（18 declarations） |
| `github.com/podhmo/minigo/internal/minireflect` | 54 | `minireflect → rvalue`（19 declarations） |

### 1.2 boundary 報告の性質

`vm` を `-test=false` で見ると、diagnostic 419件、関連する use site 2,545件、directive を挿入する suggested fix 345件だった。内訳は method 181、func 105、field 99、type 22、const 7、var 5。

代表的な報告:

- `vm/frame.go` の `deferredCall` / `callTyps` / `frame` の内部フィールドを `loop`・`panic`・`frameFree` が触る
- `vm/selectsite.go` の selector cache 型を `composite` や `loop` が触る
- `compile/assign.go` の `compiler` メソッドを `call`・`stmt`・`typehint` が呼ぶ
- `vm/assert.go` の `sameTypeDef` / `tdName` / `typeExprName` を `binop`・`convert`・`generic` が呼ぶ

このうち前半は、minigo の意図的なファイル分割と declscope の前提が衝突している。`compiler` のメソッド群は1つの compiler 実装を読みやすさのために `assign.go`・`call.go`・`stmt.go` などに分けたもので、相互呼び出しは自然である。`vm` の `frame` も hot path の中心データ構造で、`loop`・`call`・`panic`・`frame_free` が協調して触れる。これらをすべて shared と注釈するなら boundary の意味は薄れ、private のままにするなら既存実装をファイル単位ではなく抽象単位で見ている現状と衝突する。

一方、`assert.go` の汎用 helper は違う種類の信号である。`sameTypeDef` は `binop` / `convert` から多く使われ、`tdName` は 84箇所の use site が関連付けられていた。型の表示名や同一性判定は assert 固有ではない。こうした宣言は shared と明示するか、型 utility のファイルへ移す候補になる。declscope の出力は「ファイル名と中身の所有権が合っていない場所」のカタログとして読むのが適切だった。

### 1.3 naming rule

README の推奨設定を試した。

```yaml
rules:
  naming:
    qualify: ondemand
    exported: true
```

boundary とは別に 2,896件の `qualify` 報告が出た。`vm` だけで 453件。例:

```text
func sameTypeDef does not carry namespace "assert" anywhere in its name;
move it to the file it belongs to, or give it a name that carries "assert"
(assertSameTypeDef is one candidate, not necessarily the best)
```

このルールは改名より先に「その宣言は本当にそのファイルのものか」を問うものとして有用だが、既存コード全体に適用すると量が大きすぎる。`assertSameTypeDef` のような機械的改名を採る設計ではないので、minigo では boundary / shrink の評価より後回しでよい。

### 1.4 shrink の結果

`shrink` は analyzer とは別に、`internal/` 以下で package 外から使われていない exported declaration を探す。

```sh
/tmp/minigo-declscope/declscope-bin shrink ./...
```

結果は 123件。内訳は func 87、field 16、var 11、const 5、type 4。package 別の主なもの:

| package | 件数 | 例 |
|---|---:|---|
| `internal/stdlib` | 48 | `NamedSized`, `BytesSliceOf`, `YieldOK`, `SeqFn`, `ScriptYield` |
| `internal/hostbridge` | 39 | `HostGenericTyp`, `NilChanValue`, `JoinDisplay`, `IntOf`, `PoolType` |
| `internal/testrun` | 14 | discovery result struct fields |
| `internal/archcheck` | 11 | `Check`, `CheckSizes`, `BannedCalls` など |
| `internal/typedef` | 3 | `ReqKey`, `PlainReqName`, `SpecType` |
| `internal/source` | 2 | `ParseFilesSeq`, `New` |

例えば `internal/hostbridge.IntOf` は `internal/stdlib.IntOf` とは別物で、hostbridge package 内からだけ使われている。internal package の中で exported のまま残っているだけなら、unexport してよい候補である。`shrink` は boundary 編より直接リファクタリング対象を出した。

ただし本来の checkout では、93件の fix が次の理由で保留される。

```text
the build list of the nested module example.com/test cannot be read ...
its go.mod needs updates
```

原因は `examples/convert-define/testdata/success/go.mod` である。この module は `github.com/podhmo/minigo/examples/convert-define` を replace しているが、その先が依存する `github.com/podhmo/minigo v0.0.0` を replace していないため、`go list -m all` が失敗する。検証のため一時的に `go.mod` を直すと、同じ123件のうち 93件に fix が出た。残りは external tests、build-excluded file、名前衝突などの保守的な保留理由だった。

これは fixture を直せという意味ではない。testdata の module が意図的に最小構成になっている可能性はある。ただし shrink の精度評価としては、**1つの壊れた nested module が module-wide な fix 判定を広く保留させる**ことが分かった。保守的な動作としては正しい。

### 1.5 導入するとしたら

`baseline` を生成すると 1,531 violation（boundary 1,408 + overexported 123）が 45KB / 1,881行で記録された。生成は warm cache で 4.09s だった。

```sh
/tmp/minigo-declscope/declscope-bin baseline -o /tmp/minigo-declscope/baseline.yaml ./...
```

導入案としては3つある。

| 案 | 内容 | 評価 |
|---|---|---|
| baseline 導入 | 既存違反を全部記録し、新規違反だけ止める | 実現可能。ただし boundary の意味づけを決めないまま大量の現状を封印する |
| `defaults.unexported: shared` | 既定を現行 Go と同じにし、explicit private だけ守る | brownfield 向き。新規 boundary は書いた場所だけに限定される |
| shrink だけ採用 | internal API の exported 幅だけ見る | 現状最も信号対雑音比が高い。module fixture の扱いを先に決める必要がある |

boundary analyzer を本格導入するなら、`vm` / `compile` / root package について「ファイル分割は所有権分割か」という設計判断が先である。`//declscope:namespace` や `//declscope:core` で広くグループ化するなら導入できるが、大半を同じ namespace にするなら監視できる境界は残り少ない。逆に細かい namespace を保つなら、現状の大量違反を意図的な shared として整理する必要がある。

## 2. declscope を minigo 上で実行する

### 2.1 動いた部分

`skill list` は minigo 上で完走した。

```sh
cd /tmp/minigo-declscope/declscope
/tmp/minigo-declscope/minigo-bin run ./cmd/declscope -- skill list
```

これは CLI entry、埋め込み data、file system の読み出し、text output が少なくとも一部動くことを示す。ただし解析はしていない。

### 2.2 blocker 列

解析コマンドは未改造では動かない。観測した順序は次の通り。

| 段階 | 症状 | 性質 |
|---|---|---|
| `-V=full` | `undefined: os.Executable` | minigo の host binding 不足。version 表示だけの問題 |
| `./internal/...` 解析 | `undefined: syscall.SysProcAttr` | `x/tools/internal/gocommand` が process group 設定で参照 |
| process group を抜く shim 後 | `cannot use int64 as int` in `gocommand.GoVersion` | `fmt.Sscanf` が interpreted code の `*int` 出力に int64 を書き込む |
| int64 に読む shim 後 | `json: cannot unmarshal string into Go struct field jsonPackage.Module.Time of type time.Time` | `go list -json` の decode。host `time.Time` の `UnmarshalJSON` が効いていない |
| `Module.Time` を string に変える shim 後 | `cannot take address of topTypeSet` in `go/types` init | 本質的な壁。型検査パッケージの初期化に入って落ちる |

shim は upstream 提案ではなく、次の壁を観測するための一時的なものである。特に process group 除去は `x/tools/internal/gocommand` の cancellation semantics を壊す（実際、native test `TestCancel_ProcessGroup` は失敗する）。`Module.Time` の string 化は API を変えている。したがって「shim で動いた」とは言えない。

### 2.3 最小 repro

最後の blocker は declscope なしでも再現する。

```go
package main

import (
	"fmt"
	"go/types"
)

func main() {
	fmt.Printf("%T\n", types.SizesFor("gc", "amd64"))
}
```

結果:

```text
minigo: runtime trap: cannot take address of topTypeSet
at /usr/local/go/src/go/types/interface.go:32:55 in types.__init__()
	var emptyInterface = Interface{complete: true, tset: &topTypeSet}
```

`fmt.Sscanf` の問題も小さく再現する。

```go
package main

import (
	"fmt"
	"slices"
)

func main() {
	tags := []string{"go1.1", "go1.27"}
	for _, tag := range slices.Backward(tags) {
		var version int
		if _, err := fmt.Sscanf(tag, "go1.%d", &version); err != nil {
			continue
		}
		fmt.Printf("%T %v\n", version, version) // minigo: int64 27 / int64 1
	}
}
```

`encoding/json` + `time.Time` も再現する。

```go
var v struct{ T *time.Time }
err := json.Unmarshal([]byte(`{"T":"2026-01-02T03:04:05Z"}`), &v)
// minigo: json: cannot unmarshal string into Go struct field .T of type time.Time
```

### 2.4 実行可能性の結論

現状の minigo では declscope の解析は実行できない。理由は単なる未バインド関数の数ではなく、declscope が `go/analysis` 経由で `go/packages` と `go/types` を必要とすることである。

gosimilarity は `go/parser` / `go/ast` 中心で、依存の少ない部分だけを直せば動いた。declscope は型検査器そのものを必要とする。`go/types` を source interpretation で通すか、host binding として大きな API surface を用意するかのどちらかが必要で、これは minigo の「`go/types` / `go/packages` / `go list` を使わない」設計制約と正面から衝突する。ここでの `go list` 禁止は minigo 実装側の話であり、実行対象のプログラムが内部で使う分には直接の禁止ではないが、interpreter がその依存 graph を実行できるかという点では同じ壁に当たる。

## 3. パフォーマンス

### 3.1 ネイティブ計測

同一マシン、module cache / build cache warm 後の値。

| 実行 | wall | user | max RSS |
|---|---:|---:|---:|
| `survey -format json ./...` | 0.63–0.65s | 2.01–2.16s | 310MB |
| `survey -test=false` | 0.58–0.61s | 1.46–1.54s | 198MB |
| analyzer `./...` | 0.66–0.69s | 2.19–2.25s | 345–352MB |
| analyzer `-test=false` | 0.54–0.55s | 1.41–1.49s | 200MB |
| `shrink ./...` | 3.45–5.40s | 13.86–24.57s | 1.45–1.82GB |
| `baseline ./...` | 4.09s | 16.08s | 1.76GB |

初回の cold run は survey で 10.44s だった。2回目以降は Go の cache が効き、1s を切る。`shrink` は package loading だけでなく module-wide の reachability / SSA 側の仕事をするため、analyzer より一桁重い。

### 3.2 ネイティブ profile

analyzer `./...` の cpuprofile / memprofile を見た。0.69s の run で総 allocation は約474MB。

| 領域 | 観測 |
|---|---|
| GC | `gcDrain` cumulative 27.7% |
| `go/types` | `recordTypeAndValue` 102MB（21.6%）、`recordUse` 35.9MB（7.6%） |
| AST inspector | `inspector.traverse` 87MB cumulative（18.4%） |
| declscope 固有 | `collection.collectRefs` 約6.6MB（1.4%） |

declscope 固有の処理は小さく、成本体は package loading・parser・type checker である。したがって native declscope 自身には、minigo に移植できそうな局所的な性能改善の種はほぼ見えなかった。仮に minigo 上で動いたとしても、ボトルネックは `go/types` の解釈実行になるはずで、gosimilarity よりかなり重いワークロードになる。

### 3.3 minigo 側の性能チューニングへの示唆

今回は解析本体に到達しないため、**測定に基づく VM 性能改善候補は出せなかった**。これは gosimilarity 実験との大きな違いである。

代わりに見つかったのは correctness / coverage の入口である。

- `os.Executable` 未バインド
- `syscall.SysProcAttr` 未バインド（Unix process group 設定）
- `fmt.Sscanf` の整数出力幅の型問題
- host `time.Time` への JSON unmarshal で `UnmarshalJSON` が効かない問題
- `go/types` package init で package-level var の address 化に失敗する問題

これらは性能ではなく、先に直すべき正しさの問題である。特に最後の `go/types` は直したとしても次に型検査器全体の実行成本が来る。`shrink` が native で 1.8GB RSS まで行くことを考えると、interpreted execution のメモリ増幅は性能問題として非常に大きい可能性があるが、現状は推測の域を出ない。

## 4. 結論

declscope は minigo に対して、gosimilarity とは別種の価値を持つ。

- boundary analyzer: 現状のファイル分割設計と衝突するため、大量報告をそのまま修正対象にはできない。ただし「ファイル名と所有権が合っていない helper」の発見には使える
- naming rule: 全量適用は現実的でないが、置き場所の悪い宣言を考える材料になる
- shrink: 最も実用的。internal package の不要な exported surface を具体的に列挙した
- minigo 上の実行: 現状不可。`go/types` / `go/packages` 依存が壁で、小さな shim で届く範囲ではない
- performance: minigo 側のチューニング材料は得られなかった。native 側の成本体も type checking で、declscope 固有の処理ではない

次に action にするなら、boundary analyzer の採否とは切り離して、`shrink` が挙げた internal export candidates と nested module fixture をどう扱うかを別途検討するのがよい。minigo 本体側では、今回見つかった blocker を TODO に記録した。
