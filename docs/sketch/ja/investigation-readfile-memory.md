# os.ReadFile の `[]byte` 表現についての観測調査

- status: `implemented` — 観測と方針整理に続き、`*runtime.Slice` の compact byte backing として production 実装済み。

issue [#950](https://github.com/podhmo/minigo/issues/950) の調査メモ。予測ではなく、2026-12-21 に手元で行った prototype と differential probe の観測結果を整理する。結論だけ先に書くと、**小さな `GoValue` box + fast path では漏れを塞げない**が、**host backing を第一級の slice 表現として扱う方向には大きな性能上の余地がある**。ただし「完全に漏れがない」と言える状態までは到達しなかった。

## 現状

script 側の通常の `[]byte` は `runtime.Slice.Elems []runtime.Value` に 1 byte ずつ展開される。`runtime.Value` は `any` なので、host の 1 byte につき 16 byte の slot を使う。`internal/stdlib.ScriptVal` は host の `[]byte` を受け取ると、現状では全要素を eager にこの表現へ写す。

このため `os.ReadFile` は、ファイル内容そのものよりはるかに大きい script 側 backing を作る。既存の open question `readfile-mem` も同じ整理で、`.Elems` 直接参照が多いため局所修正ではないと書かれている。現行 main で production code から `.Elems` を textual に数えると 326 箇所、59 ファイルあった（`Tuple` など slice 以外の `.Elems` も含む粗い数え方）。

既に入っている改善もある。#951–#953 は byte ごとの `Named` allocation を共有値へ減らし、#955 は `io.Copy` / `strings.Builder` 系の host passthrough を改善した。つまり現状は「何もしていない」ではなく、per-byte object allocation は減ったが 16 byte/要素の backing 自体は残っている状態である。README の performance note と open question は、v0.1.0 では slice model を変えず `io.Copy` workaround を使う判断を既に記録している。

一方で、host-named slice 用の仕組みは既にかなりある。`net.IP` のような host slice を box したまま扱うため、`HostSliceOf` / `UnboxHostSlice` / `StoreHostSlice` / `ReboxHostSlice` / `AppendHostSlice` / `CopyIntoHostSlice` が存在する。この既存機構のおかげで、host `[]byte` を単純に box する実験は最初から意外と多くの操作が動いた。

## 計測

benchmark は `strings.Repeat("0123456789abcdef\n", 64*1024)` で作った約 1.11MB のファイルを 20 回 `os.ReadFile` し、`len(string(b))` を合計するもの。script が確実に同じ入力を読むよう、毎回 `os.WriteFile` で作り直すのではなく、setup で 1 回だけ書いた。

| 系 | 実行時間 | run 中の total allocation | 観測 |
| --- | ---: | ---: | --- |
| compiled Go | 4–6ms | 未計測 | oracle |
| 現行 minigo | 259–367ms（中央値 289ms） | 440.76MB | eager unbox + 要素走査 |
| eager + host backing + `string` fast path | 169–230ms（中央値 190ms） | 419.50MB | 速くなるが allocation はほぼ残る |
| host `[]byte` box 実験（最終版） | 23–24ms | 79.48MB | 大きく改善 |
| `io.Copy` + `strings.Builder` workaround | 30–43ms | 140.85MB | 現行でも使える回避策 |

### production 実装の再計測

first-class compact byte backing 実装後に、同じ約 1.11MB × 20 回の harness で accessor 化直前の base と同時計測した。run 全体の差分なので compile コストも含む。

| 系 | 実行時間 | run 中の total allocation |
| --- | ---: | ---: |
| accessor 化のみの base | 243–278ms | 404.47–404.51MB |
| compact byte backing 実装 | 14–18ms | 43.22–43.26MB |

compiled Go の 4–6ms には届かないが、eager 表現由来の 16 byte/要素 backing は消え、時間と allocation の主差は閉じた。残りは interpreter 自体の compile / dispatch コストである。

補足:

- total allocation は engine 起動や script compile も含む run 全体の差分。したがって 79.48MB がそのまま削減後のファイル処理コストではない。それでも 440MB から 80MB 弱まで下がることは、per-byte `[]runtime.Value` 表面が消えたことを示している。
- box だけで `string(b)` fast path を入れない実験では 189–191ms、total allocation 445MB 程度だった。`string(b)` の conversion が generic unbox を呼び、結局 per-byte 展開するためである。**box 単体では issue の主ケースを解かない**。
- 密な `for i, c := range b` loop は、現行でも box でも 3.7–4.8s 程度だった。host byte の read 自体は速くできるが、22M 回の script loop そのものが支配的で、compiled Go の 67ms には届かない。compact 化は allocation と indexing/conversion を改善するが、インタプリタの elementwise loop を compiled Go 並みにはしない。

## 試した案

first-class compact byte slice そのものは全面実装しなかった。`.Elems` 依存が大きく、検証用の partial implementation では逆に「読める操作だけ速いが意味が違う」結果を測る可能性が高いため、今回は既存 host-slice 機構に乗る `GoValue` を compact host-backed byte slice の低コスト proxy として使った。backing が host のままなので性能上限と aliasing/capacity/type identity の漏れ分類には有効だったが、script type metadata の置き場所は本物の compact 表現とは違う。この節の性能数値は観測値、設計評価は観測からの推論である。

捨て prototype の patch 自体は[この gist](https://gist.github.com/podhmo/087e3f4b7ca027904e5a0ef85dc8042f)に保存した（production 向けではなく、漏れ分類の証跡）。13 files / +246/-20 行で、host array pointer に unsafe (`reflect.NewAt`) を使う箇所や、arch rule 違反の依存（`internal/stdlib/slices` → `internal/vm`）を含む仮置きがある。

### 案1: 現状維持 + 利用側 workaround

`os.ReadFile` の結果を script slice にせず、`io.Copy` や `strings.Builder` など host 側で streaming する。観測では 30–43ms、140.85MB だった。compiled Go や box 実験には及ばないが、現行の eager `ReadFile` + `string` よりは十分に速い。

これは correctness risk が最も小さい。ただし script 作者が毎回避けなければならず、issue の「普通に書くと遅い」は残る。

### 案2: eager 表現を保ち、`string(b)` だけ fast path にする

`ScriptVal` で eager `Elems` を作りつつ host backing も保持し、`string(b)` は host backing から直接作る prototype を試した。結果は 289ms 程度から 190ms 程度まで改善したが、total allocation は 440.76MB から 419.50MB にしかならなかった。

これは representation を変えないので比較的低リスクだが、メモリ問題をほぼ解かない。本線の解としては弱い。 tactical な partial optimization としてはあり得るが、issue の主訴求であるメモリ支配を残す。

### 案3: host `[]byte` を `GoValue` に box し、漏れを個別に塞ぐ

`ScriptVal` の `[]byte` を `*runtime.GoValue` に変える prototype を作り、漏れた箇所を順に観測して潰した。最終的な実験 diff は 13 ファイル、+246/-20 行だった。主な修正観測は次の通り。

- `string(b)` は generic unbox 前に host backing から直接 copy する必要があった。これが性能の本体だった。
- host slice の slicing が `GoValueOf` を通ると plain `[]byte` だけ eager unbox され、capacity と aliasing が失われた。slice 結果を host backing の view のまま返す必要があった。
- byte / uint8 は alias だが reflect 表記は `[]uint8` になるため、`any(b).([]byte)` が一度は失敗した。anonymous byte slice assertion の対応が必要だった。
- `type B []byte` へ conversion した値は method dispatch のための script type tag が必要だった。反対に `net.IP` を `[]byte` に conversion したときは host named type を剥がす必要だった。どちらも backing は共有しなければならない。
- `fmt.Appendf` の `ByteSlice` adapter、`reflect.DeepEqual` の host/script slice 比較は representation 差を直接見ていた。
- `slices.Grow` / `slices.Clip` / `slices.Insert` は snapshot 経由だと spare capacity が失われ、capacity だけでなく `Insert` の backing 共有も狂った。host backing 上で直接処理する必要があった。
- `(*[N]byte)(b)` は snapshot conversion だと双方向の aliasing が壊れた。実験では host array pointer を unsafe に mint し、host pointer 側の index/slice/len/cap を通すと Go と一致した。
- `range` の host byte read は `GoValueOf` だと余計な boxing をするので、byte fast path が必要だった。ただし dense loop 全体では interpreter overhead が支配的だった。

この最終実験では、

- `go test ./integrationtest` は pass
- hand-written semantics probe（index/slice/append/copy/range/spread/conversion/named type/json/reflect/clear/aliasing）は Go と一致
- 160 case・958 行の randomized byte-slice operation probe では、len と内容の値は 1 件も Go とずれなかった
- array pointer と element pointer の aliasing probe も Go と一致

一方で、cap だけは残った。例えば `slices.Clone` は Go では len 5 の `[]byte` clone が cap 8 になるが、実験では snapshot 側が cap 5 になる。`slices.Insert` の realloc growth でも Go 16 に対し実験 8 の例が残った。原因の一部は、script snapshot backing が `[]runtime.Value`（要素 16 byte）で、host `[]byte`（要素 1 byte）と size class が違うことである。host backing を直接使う操作ほど Go に近づくが、snapshot に落ちると capacity semantics が狂う。

また full `go test ./...` では semantic failure ではなく architecture/budget failure が出た。実験では `internal/stdlib/slices` が `internal/vm` を import して arch allow list に違反し、複数ファイルが行数 budget を超えた。production 化には設計上の移動・分割も必要ということである。

## 観測された漏れの性質

漏れは単純な index/append/copy よりも、次の 4 系統に集中した。

1. **backing aliasing**: slice、append within capacity、`slices.Insert`、array pointer conversion が同じ memory を見るか。
2. **capacity**: spare capacity、full slice expression、`Grow` / `Clip` / `Insert` / `Clone` の cap。
3. **type identity**: `byte` / `uint8` spelling、`type B []byte` の method、`net.IP` から `[]byte` への type erasure。
4. **representation を直接見る adapter**: `fmt.Appendf`、`reflect.DeepEqual`、range、stdlib slice helpers。

重要なのは、これらの多くは byte 固有ではなく host-backed slice 一般の問題として現れたことだ。ただし byte / uint8 alias と「plain `[]byte` は method を持たないが host named byte slice は持つ」という点が、byte slice で顕在化した。

## 案の評価

| 案 | 性能 | correctness risk | 評価 |
| --- | --- | --- | --- |
| 現状維持 | 悪い | 既存 behavior は変わらない | issue は残る |
| `io.Copy` workaround | かなり良い | ほぼない | 今すぐの利用側回避策として有効 |
| eager + `string` fast path | 少し良い | 小さい | メモリを解かないので本線ではない |
| `GoValue` + 少数 fast path | とても良い | 高い | 漏れる。production に入れてはいけない |
| `GoValue` を host-backed slice として体系的に扱う | とても良い | 中〜大 | 実験では効くが、特殊 case と設計移動が多い |
| first-class compact byte slice | とても良い見込み | 大 | 正しい置き場所だが `.Elems` 依存の大規模監査が必要 |

## box/unbox は安全にできるか

**「`ScriptVal` で `GoValue` に返し、`string(b)` などへ fast path を足す」という形では、安全な漏れのない対応はできない。** 実際に aliasing、type identity、stdlib adapter、array pointer conversion で漏れを観測した。

**「host backing を第一級の slice 表現として扱い、conversion・type tag・append/copy/slice/array pointer・stdlib helper まで direct に意味づける」なら、値・aliasing・type identity として観測した漏れは個別に塞げた。** integration test、hand-written probe、randomized probe の値が通ったことは、不可能ではないことを示している。

ただし、完全に漏れがないとはまだ言えない。少なくとも次が残る。

- cap の exactness が `slices.Clone` / `Insert` などに残る
- `.Elems` を読む全 surface の監査が終わっていない
- generic `GoValue` は host object として扱う共通経路と衝突しやすく、今後も adapter が増えるたびに漏れやすい
- 実験は `internal/stdlib.ScriptVal` の経路を変えただけで、`hostbridge.GoValueOf` にある別の `[]byte` unbox 経路までは一本化していない。production では boundary policy を中央化しないと representation が経路ごとに混在する
- array pointer conversion の実験は unsafe に host array pointer を mint する形だった。first-class compact slice に custom reference を持たせる設計なら避けられる可能性はあるが、少なくとも generic hostbox の延長ではこうした低級対応が出てくる
- production 化すると arch rule と file budget に抵触する規模の変更になる

したがって、これは「小さな performance patch」ではなく、memory model の project である。

## 落とし所

推奨する落とし所は次の形である。

1. **ad hoc な `GoValue` patch は production に入れない。** 今回の prototype は proof of concept と漏れ分類の材料として使う。
2. **正筋は first-class compact byte slice** とする。ただし naive な per-value copy-on-write は危ない。write 時に 1 つの value だけ materialize すると、sub-slice、append alias、array pointer が別 backing を見て今回観測したのと同種の漏れになる。backing object を共有し、aliasing 単位で materialize するか、最初から host backing write-through を native にする必要がある。
3. compact 表現の形も重要だと考える。`runtime.Bytes` を `*runtime.Slice` と並ぶ別型として足すだけなら、今回 `GoValue` で観測したのと同じく type switch / adapter の long tail を踏む可能性が高い。script type identity を保てる点では `GoValue` より良いが、それでも各所に新しい case は必要である。本命は `*runtime.Slice` のまま compact backing を持たせるか、直接 `.Elems` access をなくす accessor / `SliceLike` 前置リファクタを行い、compact backing が representation detail として差し替わる形である。これは `.Elems` 326 箇所・59 ファイルという観測コストと整合する。
4. まず core operation を対象にする。`len/cap/index/range/slice/append/copy/conversion/string/host roundtrip/type assertion` までが minimum viable semantics で、read-only fast path だけでは不十分だった。
5. `slices.*` の capacity-sensitive な helper は第二段階でよいが、`Insert` のように backing mutation が値として見えるものは先に扱う。`Clone` の allocation-size exact cap は、現行 eager 表現でも既にずれているので、最初の blocker にはしない。
6. 実装前に byte slice 専用の differential case corpus を入れる。少なくとも、append within capacity、sub-slice aliasing、full slice expression、`slices.Insert/Delete/Grow/Clip`、named byte slice、`net.IP` conversion、`json.Marshal`、`reflect.DeepEqual`、element pointer、array pointer conversion を固定する。
7. 利用者向けの即時策は引き続き `io.Copy` / `strings.Builder` である。engine 変更なしで 30–43ms まで落ちる観測だった。

既存の `improvement-ideas.md` は compact 案を推し、`GoValue` boxing は special case が増えるとして退けていた。今回の観測は、この判断を概ね補強する。ただし修正点がある。`GoValue` 実験は「性能が出ないから駄目」ではなかった。性能は非常に出た。問題は、generic host object として扱われるために type identity と adapter surface で漏れ、その漏れを個別に追う設計になることだった。したがって compact 案を選ぶ理由は performance ではなく、**script slice semantics の置き場所を一級化できるか**に置くべきである。さらに、compact 案も単なる別型追加なら同じ adapter 問題を踏むため、先に `.Elems` access の整理が要るというのが今回の観測からの修正である。
