# 計画: 並行処理の所有権を整理する（#1062）

- status: `paused` — 段階 0 と 1 は実装した（2026-12-27、§8）。段階 2 以降には進まない（§7）
- 日付: 2026-12-26（main 4778889 で確認）
- 対象: [#1062](https://github.com/podhmo/minigo/issues/1062)

## 1. 結論

大きな作り直しから始めない。先に、いまの main で再現する 4 つの不具合を個別に直す。そのあと、同じ種類の不具合が増えない構造へ少しずつ移す。

| 段階 | 内容 | 規模 | 終わりの条件 |
|---|---|---|---|
| 0 | 再現した 4 つのうち、設計を待たずに直せる 2 つを直す | 小 PR 2〜3 本 | `StringData` と `reflect` の再現が通る |
| 1 | 初期化中のパッケージを、別の goroutine に見せない | 中 PR 1〜2 本 | §3.1 の 2 つの例が両方通る |
| 2 | プロセスの寿命を `process.Proc` に集める | 中 PR 2 本 | 終了後の受付が 1 か所で拒否され、`procDead` がなくなる |
| 3 | host callback の入り方を、登録時に決める | 中 PR 2〜3 本 | `sync.Pool.New` の再現が通り、goroutine id で入り方を決める箇所が互換用だけになる |
| 4 | 公開後に書き換えない規則を、検査で守る | 小 PR 2 本 | AST の書き換えを CI が検出する |

段階 0 と 1 は、#1062 を進めるかどうかと関係なく価値がある。段階 1 の不具合は、`minigo run` で動かす普通の Go で起きる。段階 2 以降は、`Engine.Call` を並行に呼ぶ使い方をどこまで保証するかで優先度が変わる（§7）。

## 2. issue を書いたときとの差分

issue の「最初の一歩」のうち、C は最小の形が入り、B は最初の一歩だけが済んでいる。

| 項目 | issue の時点 | いま |
|---|---|---|
| `VM.proc` の競合 | 修正 PR が open | [#1061](https://github.com/podhmo/minigo/pull/1061) で `atomic.Pointer` になった |
| C: 負荷をかけるハーネス | なし | [#1063](https://github.com/podhmo/minigo/pull/1063)。`make concurrency-stress`、4 ケース（[concurrency-stress.md](../../concurrency-stress.md)） |
| B: callback とプロセスの対応 | 保持した caller が次のプロセスで動けた | [#1064](https://github.com/podhmo/minigo/pull/1064) の `processCaller` が、登録時のプロセスに固定する |
| callback を持つ host field | 未分類 | [#1278](https://github.com/podhmo/minigo/pull/1278) で分類した。`Retain` と field ごとの方針表は未実装（[process-callbacks.md](../../process-callbacks.md)） |
| 配列長の表（A） | プロセス全体で 1 つ | `PackageInstance` ごと。持ち主のない合成ノードだけが共有の表に残る |
| `vm/vm.go` の分割 | 17k 行で未着手 | `internal/vm` に分割済み。プロセスは `internal/process` にある |
| lazy 初期化のモデル | なし | [spec/lazypkg.qnt](../../../spec/lazypkg.qnt)（Quint） |

issue の未決事項だった「ファイル分割を待つか」は、もう考えなくてよい。

まだ残っているのは次の 3 つ。

- `ReleaseProc` は今も `proc` を nil に戻し、「終わった」と「まだない」を `procDead` で区別している（`internal/vm/sched.go`）。
- callback の入り方は goroutine id の比較で決めている（`internal/vm/call.go` の `callBoundedCatch`、`internal/vm/processcaller.go`）。パッケージの初期化と、host 呼び出しの projection も goroutine id を使う。
- `TypeDef` の公開フィールドは、公開後も書ける。守っているのは約束だけである。

## 3. いまの main で見つかった不具合

`make concurrency-stress` は 4 ケースとも通った。そこで、`testdata/difffuzz` のうち `var` 宣言や `os` の利用などを文字列で除いた 654 件を、一時的なハーネスで動かした。1 つの Engine から 4 goroutine が 2 回ずつ `main` を呼び、これを Engine 3 つで繰り返し、`-race` を付けた。所要時間は約 3 分。

635 件が通り、19 件が失敗した。失敗には、スクリプト自身が共有変数を書き換えるもの（`addr_imported_global` など）、同じ flag を 2 度登録するもの、もともと trap するのが正しいものが含まれる。それらを除いて原因を追い、最小の例まで絞れたのが次の 4 つである。どれも逐次に呼べば通る。

| | 不具合 | 起きる条件 | race detector |
|---|---|---|---|
| 3.1 | 初期化中のパッケージが見える | **1 つのスクリプトの中**の goroutine | 報告なし |
| 3.2 | `unsafe.StringData` の `concurrent map writes` | **1 つのスクリプトの中**の goroutine | 報告あり |
| 3.3 | 別の Call の終了に巻き込まれて `process exited` になる | 並行な `Engine.Call` | 報告なし |
| 3.4 | deadlock の誤判定と、その後に取れなくなる lock | 並行な `Engine.Call` | 報告なし |

**4 つのうち 3 つは race detector に出ない。** データ競合ではなく、寿命と順序の誤りだからである。ハーネスには、競合の検出に加えて結果の照合が要る。

### 3.1 初期化中のパッケージが見える

次は `go run` では動くが、`minigo run` では 3 回とも `unsupported types: int64 > runtime.Nil` で落ちた。

```go
for i := 0; i < 4; i++ {
	wg.Go(func() { fmt.Println(new(big.Int).SetUint64(1<<64 - 1).String()) })
}
```

メソッド呼び出しは、宣言元のパッケージを初期化してから本体を動かす。ただし条件が `p.State() < Initializing` なので（`internal/vm/call.go` の `callWindow`。`composite.go` にも同じ条件がある）、別の goroutine が初期化している最中だと、待たずに本体へ進む。その結果、まだ束縛されていない定数を nil として読む。

条件を `<= Initializing` に変えるだけでは足りない。試すと上の例は直ったが、次の正しい Go が止まった。

```go
var a = viaGoroutine()

func viaGoroutine() bool {
	ch := make(chan bool)
	go func() { ch <- T{}.M(50) }() // 初期化の中で起動した goroutine が、同じパッケージを使う
	return <-ch
}
```

「初期化を担当しているか」は、goroutine id ではなく、起動元から引き継ぐ情報で判断する必要がある。#1062 の B が言う「実行の文脈を明示する」が必要になる具体例である。

### 3.2 `unsafe.StringData` の表

`internal/stdlib/unsafe/unsafe.go` の `strDataBacks` は、lock のない map である。8 goroutine から呼ぶと Go の `fatal error: concurrent map writes` になり、host のプログラムごと落ちる。recover もできない。

この表は項目を消さないので、文字列の種類が増えるだけメモリも増える。

### 3.3 別の Call の終了に巻き込まれる

経路は 2 つある。

- **`reflect`:** `minireflect.Env` は、最後に来た caller を Engine に 1 つだけ記録する。`Type.Method(i).Func` はこの caller を使うため、別の Call の caller を拾うことがある。その Call が終わると `reflect.Value.Call: minigo: process exited` になる。初期化済みの状態で、300 回中 36 回失敗した。
- **`sync.Pool.New`:** パッケージ変数の `sync.Pool` を並行に使うと、16,000 回中 1,802 回が `process exited` で失敗した。コードを読む限り、`New` は最初に束縛した VM に残っていて、その VM が別の Call で使用中だと、そちらのプロセスの子として動く。

`log.Println` と `encoding/json` のオプション関係のケースでも同じエラーが出た。`sync.Pool` が原因の可能性はあるが、確かめていない。

[process-callbacks.md](../../process-callbacks.md) は、`sync.Pool.New` を「再利用できる factory」に分類し、既存の動作を保つとしている。逐次の再利用ではそれで正しいが、並行に呼ぶと成り立たない。

### 3.4 deadlock の誤判定

パッケージ変数の `sync.Mutex` を 0.6 秒持つ関数を、2 つの Call から同時に呼ぶと、片方が `all goroutines are asleep - deadlock!` で失敗する。deadlock の判定はプロセスごとに行うので、lock を持っているのが別の Call だと分からない。

失敗したあとも影響が残る。1 秒待って 1 つだけ呼んでも、同じエラーになった。`Lock` は補助の goroutine で実行していて、プロセスが終わっても止まらない。あとから lock を取り、誰も解放しないためと考えられる。

## 4. 目指す形

守る規則は 3 つ。型の名前より、この規則のほうが大事である。

1. **公開した定義は書き換えない。** 遅れて計算する値は、完成してから一度だけ公開する。
2. **実行の状態は、持ち主の goroutine だけが触る。** 別の goroutine から入るときは、必ず新しい実行の文脈を作る。
3. **誰のために動いているかは、引数で渡す。** goroutine id や「最後に来た caller」から推測しない。

| 役割 | いまの型 | 持つもの |
|---|---|---|
| Session | `PackageInstance` など | パッケージ変数、初期化の状態 |
| Process | `process.Proc` | 寿命、受付、最初の失敗、deadlock の計算。別のプロセスに変わらない |
| Thread | `VM` の大部分 | frame、panic、memo。1 つの goroutine だけが使う |
| Root | `VM.Call` / `EnsureProc` | 呼び出しごとに Process を作る入口 |

段階的なロードは変えない。#1062 の調査で決めたとおり、全体を先に読んで固定する案は採らない。

## 5. 段階ごとの作業

### 段階 0: 再現を固定し、独立した不具合を直す

1. §3 の再現は、それぞれを直す PR が `integrationtest` に一緒に入れる。落ちるテストを先に main へ入れない。
2. `strDataBacks` を lock か `sync.Map` で守る。同じ PR で、`internal/stdlib` のほかの `Install` に、Engine で共有する可変の表がないかを確かめる。項目を消さない問題は、TODO に分けてよい。
3. `minireflect.Env` に caller を記録するのをやめ、`Method` / `MethodByName` を呼んだ caller を渡す。`rvalue.go` にも `e.caller()` に頼る箇所が 2 つあるので、合わせて見る。
4. `make concurrency-stress` に、`Reflect`、`StringData`、初期化前の `math/big`、パッケージ変数の `Pool` と `Mutex` を加える。それぞれの修正と同じ PR で入れる。

### 段階 1: 初期化の見え方

1. 初期化を担当する文脈を表す値を作り、initializer が起動した goroutine に引き継ぐ。初期化が終わったら無効にする。
2. パッケージに入るときの判断を 1 つの関数に集める。いまは `callWindow`、`composite.go`、`global_resolve.go`、`Package.MemberV` に分かれている。
   - Ready なら進む。
   - 担当の文脈なら、途中の状態のまま進む（いまの循環の扱いを保つ）。
   - それ以外は、終わるまで待つ。
3. 実装の前に `spec/lazypkg.qnt` を広げる。2 つの goroutine が別々のパッケージを初期化し、interface 越しに互いのパッケージへ入ると、待ち合いになりうる。いまのモデルは goroutine を 1 つに単純化しているので、この形を扱えない。

待つ単位は 2 案あり、モデルで比べてから決める。

| 案 | 利点 | 欠点 |
|---|---|---|
| パッケージごとに待つ | 関係のないパッケージは並行に初期化できる | 互いに待つ形を検出する仕組みが要る |
| Session で 1 つの初期化 lock にする | 初期化どうしの待ち合いが起きない | スクリプトの lock を持ったまま初期化に入ると、止まる組み合わせが増える |

### 段階 2: プロセスの寿命

1. `Proc` に、受付と登録を 1 つの lock の中で行う操作を作る（仮に `Admit`）。いまの `spawn` は `Done()` を見たあとに goroutine を起動し、`EnterG` はさらにそのあとなので、間に終了が入りうる。`Kill` も同じ lock を通す。
2. `VM.proc` を作成時に決めて変えない。`VM.Call` の再利用と、`EnsureProc` の入れ子は、Root の側に残す。
3. nil と `procDead` による区別をなくす。Call の外での `Spawn` は、いまの動作（誰も終わらせないプロセス）を Root の明示的な操作として残す。
4. §3.4 の deadlock を直す。まず「同じ Session に生きているプロセスがほかにあれば、deadlock と判定しない」とする。本当に全体が止まった場合も検出できなくなるので、Session 全体で数える案は、必要になってから検討する。
5. プロセスの終了後に `Lock` が取れてしまった場合は、補助の goroutine がその場で解放する。`Lock` / `RLock` は対になる操作が分かるが、`Do` や `Wait` には当てはまらない。

終了は「新しく受け付けない」ことだけを意味する。host の処理がすべて終わったことは保証しない。

### 段階 3: callback の入り方

登録するときに、次のどれかを決める。

| 種類 | 例 | 実行の文脈 | panic |
|---|---|---|---|
| 同期 | `sort.Slice` | いまの Thread を使う | そのまま伝わる |
| 補助の goroutine | `sync.Once.Do` | 子の Thread | 待っている呼び出し元へ戻す |
| 保持 | `context.AfterFunc` | 登録時の Process に新しい Thread | プロセスを失敗させる |
| 捕捉 | FuncMap | 登録時の Process に新しい Thread（同期なら、いまの Thread） | error で返す |
| factory | `sync.Pool.New` | **使った側**の Process | 使った側へ戻す |

1. `factory` を先に実装し、§3.3 の `sync.Pool` を直す。`New` は、束縛した VM ではなく `Get` を呼んだ側の caller で動かす。`Get` を host の中から呼ばれると caller が分からないので、その場合の扱いもここで決める。
2. [process-callbacks.md](../../process-callbacks.md) にある `Retain` と field ごとの方針表を実装し、並行時の `factory` の規則を書き足す。
3. 組み込みの登録箇所を順に移す。`VMCaller` の形は変えない。種類が分からない外部の束縛には、goroutine id による判定を互換用として残す。

`Engine` の利用者が書いた束縛は、同期でも保持でも呼べる。推測を完全になくすことは、この計画の目標にしない。

### 段階 4: 公開後に書き換えない規則

1. `TypeDef` のフィールドを、公開前に決まるもの、あとから一度だけ公開するもの、表示用の一時コピーにだけ使うものに分けて、型のコメントに書く。
2. テストの前後で AST を比べる検査を加える。書いてから元に戻す変更は見つけられないので、`-race` の代わりにはならない。
3. 書き込む箇所を小さな関数に集める。フィールドの非公開化は、このあとで費用を見て決める。

配列長の表はそのまま残す。いまの形で安全に公開できていて、`TypeDef` の 1 フィールドには置き換えられない（`[N][M]T` のように、1 つの型に複数の配列が入る）。

## 6. 進め方の決まり

- 段階 0 → 1 → 2 → 3 の順に進める。段階 4 はいつ始めてもよい。
- 段階 2 と 3 は、途中で止めても main が使える大きさに分ける。`VM` を 2 つの型に分けるのは、段階 2 の 2 が済んだあとで、まだ効果があると分かった場合だけにする。
- どの PR でも `make test`、`make test-race`、`make concurrency-stress` を通す。通常の CI には短い再現だけを入れる。
- 段階 2 と 3 では、前後で `Engine.Call` 1 回と callback 1 回の所要時間を測る。goroutine id の取得は amd64 / arm64 では軽いので、速くなることは期待しない。
- 今回の 654 件を流したハーネスは残していない。段階 2 の前に、分類した一覧を持つ形で作り直す。difffuzz をそのまま並行に流す形は、スクリプト自身の競合が混ざるので使わない。

守る動作:

- 使わない import やコードは、読まない、初期化しない、trap しない。
- 逐次の `Engine.Call` は、前の Call の終了に影響されない。
- `sync.Once.Do` の中の panic は、スクリプトの `recover` で捕まえられる。
- 初期化の循環は、止まらずに trap する。

## 7. 決めてほしいこと

**決定（2026-12-27）: 保証しない。** 段階 2 以降には進まず、よく使われるライブラリの互換性を優先する。同時に呼ぶときは `NewSession` で分ける。§3.3 と §3.4 は TODO に残す。以下は判断の前に書いたもの。

**1 つの Session で `Engine.Call` を並行に呼び、パッケージ変数を共有する使い方を保証するか。**

保証するなら、段階 2 と 3 を続けて進める。保証しないなら、段階 0 と 1 で一度止め、並行に使う場合は `NewSession` で分けるよう文書に書けばよい。ただし §3.3 と §3.4 は残り、`sync.Pool` を使う標準ライブラリを通るだけでも起きうる。

推すのは、**先に段階 0 と 1 だけを進め、そこで判断する**こと。[roadmap-post-v0.1.0.md](./roadmap-post-v0.1.0.md) §7 は #1062 を見直す条件の 1 つに「新しい競合が見つかる」を挙げていて、§3 はそれに当たる。一方で、段階 2 以降が `minigo test` の柱を止めている証拠は、まだない。

## 8. 段階 0 と 1 を実装して分かったこと（2026-12-27）

§3 は計画を書いた時点の記録として残す。

- **`reflect` の不具合は、並行でなくても起きた。** パッケージ変数に置いた `reflect.Value` を、次の `Engine.Call` で呼ぶだけで `process exited` になる。`Call` と `CallSlice` を、値を作った側ではなく呼んだ側のプロセスで動かすようにした。§5 の「caller を記録するのをやめる」は不要になった。記録した caller は、メンバを探すためだけに使う。
- **初期化の待ち方は、§5 の 2 案のどちらでもない形にした。** パッケージごとに待つが、import の向きに反する待ちはしない。A が B を import しているなら、B の初期化は A を待たない。Go では B が先に終わるので、B が A の完成を期待することはないからである。モデルで比べると、goroutine id だけの判断と、文脈の引き継ぎだけの判断は、どちらも待ち合いになった。循環する待ちだけを通す規則は止まらないが、import した側が未初期化の変数を読むことがあった。
- **初期化が、先に動いていた worker に仕事を渡して結果を待つ場合がある。** worker は初期化の文脈を引き継いでいないので、単純に待たせると互いに待って止まる。worker が A の関数を呼んだとき、または A のコードが A のメソッドを呼んだときは、A の初期化から渡されたと分かるので、待たずに初期化の一部として扱う。worker のパッケージが interface 越しに A のメソッドを呼んだときは、別の goroutine が A に初めて触れた場合と見分けられない。この場合は待ち、プロセス全体が止まったと分かった時点（200 ミリ秒後）で先に進める。
- **残る違いが 2 つある。** ほかの goroutine が動いている最中に初期化するので、スクリプトの lock を持ったまま初期化を待ち、その初期化が同じ lock を必要とすると止まる。また、上の interface 越しの場合は、ticker やサーバーなどほかに動いているものがあると、プロセス全体が止まったとは判断できず、待ち続ける。
- §3.3 の `sync.Pool.New` と §3.4 は未対応で、段階 3 と 2 に残る。`unsafe.StringData` の表が項目を消さない問題は TODO に分けた。
