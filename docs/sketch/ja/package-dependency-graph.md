# minigo package dependency graph

調査時点: main `21580667` + PR working tree（2026-12-17）。`go/parser` で root module の non-test production `.go` ファイルの import を走査し、`github.com/podhmo` を省略した module-internal dependency graph を作った。external module、examples、testdata、skills は対象外。`_test.go` だけの依存も対象外である。

- packages: **96**
- direct import edges: **329**
- 矢印: **importer → dependency**
- graph 中の label は可読性のため `minigo/` 以降の相対表示。root package だけ `minigo` と表示する。

## Overview（`internal/stdlib` leaf を畳んだ transitive reduction）

`internal/stdlib/<name>` は仮想 node `internal/stdlib/*` に畳んでいる。これは実 package ではなく、50 個の stdlib leaf package 群をまとめた表示である。direct edge 141 本のうち、indirect path で到達できる edge を省いた transitive reduction は 56 本になる。reachability は同じだが、省略された direct import も存在することに注意。

```mermaid
flowchart TB
  n_minigo["minigo"]
  n_minigo_builtin["builtin"]
  n_minigo_bytecode["bytecode"]
  n_minigo_cmd_minigo["cmd/minigo"]
  n_minigo_compile["compile"]
  n_minigo_index["index"]
  n_minigo_inspect["inspect"]
  n_minigo_internal_archcheck["internal/archcheck"]
  n_minigo_internal_assetaudit["internal/assetaudit"]
  n_minigo_internal_bind["internal/bind"]
  n_minigo_internal_cmd_archcheck["internal/cmd/archcheck"]
  n_minigo_internal_cmd_genbind["internal/cmd/genbind"]
  n_minigo_internal_execution["internal/execution"]
  n_minigo_internal_hostbridge["internal/hostbridge"]
  n_minigo_internal_namesuggest["internal/namesuggest"]
  n_minigo_internal_process["internal/process"]
  n_minigo_internal_replhooks["internal/replhooks"]
  n_minigo_internal_semantics["internal/semantics"]
  n_minigo_internal_source["internal/source"]
  n_minigo_internal_spike["internal/spike"]
  n_minigo_internal_stdlib["internal/stdlib"]
  n_minigo_internal_stdlib__["internal/stdlib/*"]
  n_minigo_internal_testrun["internal/testrun"]
  n_minigo_internal_testrun_mtesting["internal/testrun/mtesting"]
  n_minigo_internal_typedef["internal/typedef"]
  n_minigo_internal_vet["internal/vet"]
  n_minigo_minireflect["minireflect"]
  n_minigo_pkg_astwalk["pkg/astwalk"]
  n_minigo_pkg_importmanager["pkg/importmanager"]
  n_minigo_pkg_locator["pkg/locator"]
  n_minigo_pkg_modulewalk["pkg/modulewalk"]
  n_minigo_repl["repl"]
  n_minigo_resolve["resolve"]
  n_minigo_runtime["runtime"]
  n_minigo_special["special"]
  n_minigo_syntax["syntax"]
  n_minigo_tools_tmpltests["tools/tmpltests"]
  n_minigo_vm["vm"]
  n_minigo_x_storybook["x/storybook"]
  n_minigo_x_storybook_fixture["x/storybook/fixture"]
  n_minigo_x_testkit["x/testkit"]
  n_minigo --> n_minigo_internal_assetaudit
  n_minigo --> n_minigo_internal_replhooks
  n_minigo --> n_minigo_internal_stdlib__
  n_minigo --> n_minigo_internal_typedef
  n_minigo --> n_minigo_internal_vet
  n_minigo_builtin --> n_minigo_compile
  n_minigo_builtin --> n_minigo_vm
  n_minigo_bytecode --> n_minigo_syntax
  n_minigo_cmd_minigo --> n_minigo_internal_testrun
  n_minigo_cmd_minigo --> n_minigo_repl
  n_minigo_compile --> n_minigo_internal_source
  n_minigo_index --> n_minigo_pkg_astwalk
  n_minigo_index --> n_minigo_syntax
  n_minigo_inspect --> n_minigo_resolve
  n_minigo_inspect --> n_minigo_runtime
  n_minigo_internal_assetaudit --> n_minigo_index
  n_minigo_internal_bind --> n_minigo_runtime
  n_minigo_internal_cmd_archcheck --> n_minigo_internal_archcheck
  n_minigo_internal_cmd_genbind --> n_minigo
  n_minigo_internal_hostbridge --> n_minigo_internal_process
  n_minigo_internal_hostbridge --> n_minigo_minireflect
  n_minigo_internal_replhooks --> n_minigo_resolve
  n_minigo_internal_replhooks --> n_minigo_vm
  n_minigo_internal_semantics --> n_minigo_index
  n_minigo_internal_source --> n_minigo_internal_semantics
  n_minigo_internal_source --> n_minigo_runtime
  n_minigo_internal_stdlib --> n_minigo_builtin
  n_minigo_internal_stdlib__ --> n_minigo_inspect
  n_minigo_internal_stdlib__ --> n_minigo_internal_bind
  n_minigo_internal_stdlib__ --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib__ --> n_minigo_minireflect
  n_minigo_internal_stdlib__ --> n_minigo_pkg_importmanager
  n_minigo_internal_testrun --> n_minigo
  n_minigo_internal_testrun --> n_minigo_internal_testrun_mtesting
  n_minigo_internal_testrun_mtesting --> n_minigo_internal_stdlib
  n_minigo_internal_typedef --> n_minigo_internal_hostbridge
  n_minigo_internal_vet --> n_minigo_runtime
  n_minigo_minireflect --> n_minigo_runtime
  n_minigo_pkg_modulewalk --> n_minigo_resolve
  n_minigo_pkg_modulewalk --> n_minigo_syntax
  n_minigo_repl --> n_minigo
  n_minigo_repl --> n_minigo_pkg_modulewalk
  n_minigo_resolve --> n_minigo_pkg_locator
  n_minigo_runtime --> n_minigo_bytecode
  n_minigo_runtime --> n_minigo_index
  n_minigo_runtime --> n_minigo_internal_execution
  n_minigo_runtime --> n_minigo_internal_namesuggest
  n_minigo_runtime --> n_minigo_internal_spike
  n_minigo_runtime --> n_minigo_special
  n_minigo_special --> n_minigo_syntax
  n_minigo_tools_tmpltests --> n_minigo_internal_testrun
  n_minigo_vm --> n_minigo_internal_hostbridge
  n_minigo_x_storybook --> n_minigo
  n_minigo_x_storybook --> n_minigo_x_storybook_fixture
  n_minigo_x_storybook_fixture --> n_minigo_runtime
  n_minigo_x_testkit --> n_minigo_internal_testrun
```

## `internal/stdlib` 内の direct import graph

stdlib leaf 同士の依存だけを direct edge のまま表示する。外部 core package への依存は overview と edge list を参照。

```mermaid
flowchart TB
  n_minigo_internal_stdlib["internal/stdlib"]
  n_minigo_internal_stdlib_atomic["internal/stdlib/atomic"]
  n_minigo_internal_stdlib_base64["internal/stdlib/base64"]
  n_minigo_internal_stdlib_bufio["internal/stdlib/bufio"]
  n_minigo_internal_stdlib_bytealg["internal/stdlib/bytealg"]
  n_minigo_internal_stdlib_bytes["internal/stdlib/bytes"]
  n_minigo_internal_stdlib_color["internal/stdlib/color"]
  n_minigo_internal_stdlib_context["internal/stdlib/context"]
  n_minigo_internal_stdlib_crand["internal/stdlib/crand"]
  n_minigo_internal_stdlib_crc32["internal/stdlib/crc32"]
  n_minigo_internal_stdlib_csv["internal/stdlib/csv"]
  n_minigo_internal_stdlib_errors["internal/stdlib/errors"]
  n_minigo_internal_stdlib_filepath["internal/stdlib/filepath"]
  n_minigo_internal_stdlib_fmt["internal/stdlib/fmt"]
  n_minigo_internal_stdlib_godebug["internal/stdlib/godebug"]
  n_minigo_internal_stdlib_goruntime["internal/stdlib/goruntime"]
  n_minigo_internal_stdlib_hex["internal/stdlib/hex"]
  n_minigo_internal_stdlib_host["internal/stdlib/host"]
  n_minigo_internal_stdlib_html["internal/stdlib/html"]
  n_minigo_internal_stdlib_htmltemplate["internal/stdlib/htmltemplate"]
  n_minigo_internal_stdlib_importmanager["internal/stdlib/importmanager"]
  n_minigo_internal_stdlib_inspect["internal/stdlib/inspect"]
  n_minigo_internal_stdlib_io["internal/stdlib/io"]
  n_minigo_internal_stdlib_json["internal/stdlib/json"]
  n_minigo_internal_stdlib_maps["internal/stdlib/maps"]
  n_minigo_internal_stdlib_math["internal/stdlib/math"]
  n_minigo_internal_stdlib_mrand["internal/stdlib/mrand"]
  n_minigo_internal_stdlib_net["internal/stdlib/net"]
  n_minigo_internal_stdlib_netip["internal/stdlib/netip"]
  n_minigo_internal_stdlib_os["internal/stdlib/os"]
  n_minigo_internal_stdlib_osexec["internal/stdlib/osexec"]
  n_minigo_internal_stdlib_path["internal/stdlib/path"]
  n_minigo_internal_stdlib_png["internal/stdlib/png"]
  n_minigo_internal_stdlib_race["internal/stdlib/race"]
  n_minigo_internal_stdlib_reflect["internal/stdlib/reflect"]
  n_minigo_internal_stdlib_regexp["internal/stdlib/regexp"]
  n_minigo_internal_stdlib_sha256["internal/stdlib/sha256"]
  n_minigo_internal_stdlib_slices["internal/stdlib/slices"]
  n_minigo_internal_stdlib_sort["internal/stdlib/sort"]
  n_minigo_internal_stdlib_strconv["internal/stdlib/strconv"]
  n_minigo_internal_stdlib_strings["internal/stdlib/strings"]
  n_minigo_internal_stdlib_stringslite["internal/stdlib/stringslite"]
  n_minigo_internal_stdlib_sync["internal/stdlib/sync"]
  n_minigo_internal_stdlib_syscall["internal/stdlib/syscall"]
  n_minigo_internal_stdlib_testenv["internal/stdlib/testenv"]
  n_minigo_internal_stdlib_texttemplate["internal/stdlib/texttemplate"]
  n_minigo_internal_stdlib_time["internal/stdlib/time"]
  n_minigo_internal_stdlib_unicode["internal/stdlib/unicode"]
  n_minigo_internal_stdlib_unsafe["internal/stdlib/unsafe"]
  n_minigo_internal_stdlib_utf8["internal/stdlib/utf8"]
  n_minigo_internal_stdlib_atomic --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_base64 --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_base64 --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_bufio --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_bufio --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_bytealg --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_bytes --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_color --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_context --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_crand --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_crand --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_crc32 --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_csv --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_csv --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_errors --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_filepath --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_fmt --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_fmt --> n_minigo_internal_stdlib_goruntime
  n_minigo_internal_stdlib_fmt --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_fmt --> n_minigo_internal_stdlib_json
  n_minigo_internal_stdlib_fmt --> n_minigo_internal_stdlib_time
  n_minigo_internal_stdlib_godebug --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_goruntime --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_goruntime --> n_minigo_internal_stdlib_context
  n_minigo_internal_stdlib_hex --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_hex --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_host --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_html --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_htmltemplate --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_importmanager --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_inspect --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_io --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_json --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_json --> n_minigo_internal_stdlib_io
  n_minigo_internal_stdlib_maps --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_math --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_mrand --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_net --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_netip --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_os --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_osexec --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_osexec --> n_minigo_internal_stdlib_context
  n_minigo_internal_stdlib_path --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_png --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_race --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_reflect --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_regexp --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_sha256 --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_slices --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_sort --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_strconv --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_strings --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_stringslite --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_sync --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_sync --> n_minigo_internal_stdlib_context
  n_minigo_internal_stdlib_syscall --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_testenv --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_texttemplate --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_time --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_unicode --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_unsafe --> n_minigo_internal_stdlib
  n_minigo_internal_stdlib_utf8 --> n_minigo_internal_stdlib
```

## module-internal dependency を持たない package

次の package は今回の対象範囲では root module 内 import を持たず、他 package からも import されていない。ただし `minigo/host` は未使用ではなく、gopls 用 public stub に対して `internal/stdlib/host` が同じ import path 文字列へ intrinsic を bind する構造なので、static import graph では孤立して見える点に注意。

- `minigo/host`
- `minigo/internal/cmd/genifaces`
- `minigo/internal/cmd/simcheck`
- `minigo/pkg/gentest`
- `minigo/tools/difffuzz`
- `minigo/tools/gomsandbox`

## Direct edge list（全 329 件）

<details>
<summary>direct import edge list を開く</summary>

| importer | dependency |
|---|---|
| `minigo` | `minigo/builtin` |
| `minigo` | `minigo/bytecode` |
| `minigo` | `minigo/compile` |
| `minigo` | `minigo/index` |
| `minigo` | `minigo/internal/assetaudit` |
| `minigo` | `minigo/internal/bind` |
| `minigo` | `minigo/internal/execution` |
| `minigo` | `minigo/internal/hostbridge` |
| `minigo` | `minigo/internal/replhooks` |
| `minigo` | `minigo/internal/source` |
| `minigo` | `minigo/internal/spike` |
| `minigo` | `minigo/internal/stdlib` |
| `minigo` | `minigo/internal/stdlib/atomic` |
| `minigo` | `minigo/internal/stdlib/base64` |
| `minigo` | `minigo/internal/stdlib/bufio` |
| `minigo` | `minigo/internal/stdlib/bytealg` |
| `minigo` | `minigo/internal/stdlib/bytes` |
| `minigo` | `minigo/internal/stdlib/color` |
| `minigo` | `minigo/internal/stdlib/context` |
| `minigo` | `minigo/internal/stdlib/crand` |
| `minigo` | `minigo/internal/stdlib/crc32` |
| `minigo` | `minigo/internal/stdlib/csv` |
| `minigo` | `minigo/internal/stdlib/errors` |
| `minigo` | `minigo/internal/stdlib/filepath` |
| `minigo` | `minigo/internal/stdlib/fmt` |
| `minigo` | `minigo/internal/stdlib/godebug` |
| `minigo` | `minigo/internal/stdlib/goruntime` |
| `minigo` | `minigo/internal/stdlib/hex` |
| `minigo` | `minigo/internal/stdlib/host` |
| `minigo` | `minigo/internal/stdlib/html` |
| `minigo` | `minigo/internal/stdlib/htmltemplate` |
| `minigo` | `minigo/internal/stdlib/importmanager` |
| `minigo` | `minigo/internal/stdlib/inspect` |
| `minigo` | `minigo/internal/stdlib/io` |
| `minigo` | `minigo/internal/stdlib/json` |
| `minigo` | `minigo/internal/stdlib/maps` |
| `minigo` | `minigo/internal/stdlib/math` |
| `minigo` | `minigo/internal/stdlib/mrand` |
| `minigo` | `minigo/internal/stdlib/net` |
| `minigo` | `minigo/internal/stdlib/netip` |
| `minigo` | `minigo/internal/stdlib/os` |
| `minigo` | `minigo/internal/stdlib/osexec` |
| `minigo` | `minigo/internal/stdlib/path` |
| `minigo` | `minigo/internal/stdlib/png` |
| `minigo` | `minigo/internal/stdlib/race` |
| `minigo` | `minigo/internal/stdlib/reflect` |
| `minigo` | `minigo/internal/stdlib/reflectlite` |
| `minigo` | `minigo/internal/stdlib/regexp` |
| `minigo` | `minigo/internal/stdlib/sha256` |
| `minigo` | `minigo/internal/stdlib/slices` |
| `minigo` | `minigo/internal/stdlib/sort` |
| `minigo` | `minigo/internal/stdlib/strconv` |
| `minigo` | `minigo/internal/stdlib/strings` |
| `minigo` | `minigo/internal/stdlib/stringslite` |
| `minigo` | `minigo/internal/stdlib/sync` |
| `minigo` | `minigo/internal/stdlib/syscall` |
| `minigo` | `minigo/internal/stdlib/testenv` |
| `minigo` | `minigo/internal/stdlib/texttemplate` |
| `minigo` | `minigo/internal/stdlib/time` |
| `minigo` | `minigo/internal/stdlib/unicode` |
| `minigo` | `minigo/internal/stdlib/unsafe` |
| `minigo` | `minigo/internal/stdlib/utf8` |
| `minigo` | `minigo/internal/typedef` |
| `minigo` | `minigo/internal/vet` |
| `minigo` | `minigo/minireflect` |
| `minigo` | `minigo/resolve` |
| `minigo` | `minigo/runtime` |
| `minigo` | `minigo/syntax` |
| `minigo` | `minigo/vm` |
| `minigo/builtin` | `minigo/compile` |
| `minigo/builtin` | `minigo/internal/hostbridge` |
| `minigo/builtin` | `minigo/internal/source` |
| `minigo/builtin` | `minigo/minireflect` |
| `minigo/builtin` | `minigo/runtime` |
| `minigo/builtin` | `minigo/vm` |
| `minigo/bytecode` | `minigo/syntax` |
| `minigo/cmd/minigo` | `minigo` |
| `minigo/cmd/minigo` | `minigo/index` |
| `minigo/cmd/minigo` | `minigo/internal/testrun` |
| `minigo/cmd/minigo` | `minigo/repl` |
| `minigo/cmd/minigo` | `minigo/resolve` |
| `minigo/cmd/minigo` | `minigo/runtime` |
| `minigo/compile` | `minigo/bytecode` |
| `minigo/compile` | `minigo/index` |
| `minigo/compile` | `minigo/internal/namesuggest` |
| `minigo/compile` | `minigo/internal/semantics` |
| `minigo/compile` | `minigo/internal/source` |
| `minigo/compile` | `minigo/internal/spike` |
| `minigo/compile` | `minigo/runtime` |
| `minigo/compile` | `minigo/syntax` |
| `minigo/index` | `minigo/pkg/astwalk` |
| `minigo/index` | `minigo/syntax` |
| `minigo/inspect` | `minigo/index` |
| `minigo/inspect` | `minigo/pkg/astwalk` |
| `minigo/inspect` | `minigo/resolve` |
| `minigo/inspect` | `minigo/runtime` |
| `minigo/inspect` | `minigo/syntax` |
| `minigo/internal/assetaudit` | `minigo/index` |
| `minigo/internal/assetaudit` | `minigo/syntax` |
| `minigo/internal/bind` | `minigo/runtime` |
| `minigo/internal/cmd/archcheck` | `minigo/internal/archcheck` |
| `minigo/internal/cmd/genbind` | `minigo` |
| `minigo/internal/cmd/genbind` | `minigo/index` |
| `minigo/internal/hostbridge` | `minigo/internal/process` |
| `minigo/internal/hostbridge` | `minigo/minireflect` |
| `minigo/internal/hostbridge` | `minigo/runtime` |
| `minigo/internal/replhooks` | `minigo/bytecode` |
| `minigo/internal/replhooks` | `minigo/index` |
| `minigo/internal/replhooks` | `minigo/internal/execution` |
| `minigo/internal/replhooks` | `minigo/resolve` |
| `minigo/internal/replhooks` | `minigo/runtime` |
| `minigo/internal/replhooks` | `minigo/syntax` |
| `minigo/internal/replhooks` | `minigo/vm` |
| `minigo/internal/semantics` | `minigo/index` |
| `minigo/internal/semantics` | `minigo/syntax` |
| `minigo/internal/source` | `minigo/index` |
| `minigo/internal/source` | `minigo/internal/semantics` |
| `minigo/internal/source` | `minigo/runtime` |
| `minigo/internal/source` | `minigo/syntax` |
| `minigo/internal/stdlib` | `minigo/builtin` |
| `minigo/internal/stdlib` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib` | `minigo/runtime` |
| `minigo/internal/stdlib` | `minigo/vm` |
| `minigo/internal/stdlib/atomic` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/atomic` | `minigo/runtime` |
| `minigo/internal/stdlib/base64` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/base64` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/base64` | `minigo/runtime` |
| `minigo/internal/stdlib/bufio` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/bufio` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/bufio` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/bufio` | `minigo/runtime` |
| `minigo/internal/stdlib/bytealg` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/bytealg` | `minigo/runtime` |
| `minigo/internal/stdlib/bytes` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/bytes` | `minigo/runtime` |
| `minigo/internal/stdlib/color` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/color` | `minigo/runtime` |
| `minigo/internal/stdlib/context` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/context` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/context` | `minigo/runtime` |
| `minigo/internal/stdlib/context` | `minigo/vm` |
| `minigo/internal/stdlib/crand` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/crand` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/crand` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/crand` | `minigo/runtime` |
| `minigo/internal/stdlib/crc32` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/crc32` | `minigo/runtime` |
| `minigo/internal/stdlib/csv` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/csv` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/csv` | `minigo/runtime` |
| `minigo/internal/stdlib/errors` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/errors` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/errors` | `minigo/runtime` |
| `minigo/internal/stdlib/filepath` | `minigo/internal/bind` |
| `minigo/internal/stdlib/filepath` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/filepath` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/filepath` | `minigo/runtime` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/stdlib/goruntime` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/stdlib/json` |
| `minigo/internal/stdlib/fmt` | `minigo/internal/stdlib/time` |
| `minigo/internal/stdlib/fmt` | `minigo/minireflect` |
| `minigo/internal/stdlib/fmt` | `minigo/runtime` |
| `minigo/internal/stdlib/godebug` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/godebug` | `minigo/runtime` |
| `minigo/internal/stdlib/goruntime` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/goruntime` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/goruntime` | `minigo/internal/stdlib/context` |
| `minigo/internal/stdlib/goruntime` | `minigo/runtime` |
| `minigo/internal/stdlib/goruntime` | `minigo/vm` |
| `minigo/internal/stdlib/hex` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/hex` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/hex` | `minigo/runtime` |
| `minigo/internal/stdlib/host` | `minigo/internal/bind` |
| `minigo/internal/stdlib/host` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/host` | `minigo/runtime` |
| `minigo/internal/stdlib/html` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/html` | `minigo/runtime` |
| `minigo/internal/stdlib/htmltemplate` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/htmltemplate` | `minigo/runtime` |
| `minigo/internal/stdlib/importmanager` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/importmanager` | `minigo/pkg/importmanager` |
| `minigo/internal/stdlib/importmanager` | `minigo/runtime` |
| `minigo/internal/stdlib/inspect` | `minigo/index` |
| `minigo/internal/stdlib/inspect` | `minigo/inspect` |
| `minigo/internal/stdlib/inspect` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/inspect` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/inspect` | `minigo/resolve` |
| `minigo/internal/stdlib/inspect` | `minigo/runtime` |
| `minigo/internal/stdlib/io` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/io` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/io` | `minigo/runtime` |
| `minigo/internal/stdlib/json` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/json` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/json` | `minigo/internal/stdlib/io` |
| `minigo/internal/stdlib/json` | `minigo/runtime` |
| `minigo/internal/stdlib/maps` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/maps` | `minigo/runtime` |
| `minigo/internal/stdlib/math` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/math` | `minigo/runtime` |
| `minigo/internal/stdlib/mrand` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/mrand` | `minigo/runtime` |
| `minigo/internal/stdlib/net` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/net` | `minigo/runtime` |
| `minigo/internal/stdlib/netip` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/netip` | `minigo/runtime` |
| `minigo/internal/stdlib/os` | `minigo/internal/bind` |
| `minigo/internal/stdlib/os` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/os` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/os` | `minigo/runtime` |
| `minigo/internal/stdlib/os` | `minigo/vm` |
| `minigo/internal/stdlib/osexec` | `minigo/internal/bind` |
| `minigo/internal/stdlib/osexec` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/osexec` | `minigo/internal/stdlib/context` |
| `minigo/internal/stdlib/osexec` | `minigo/runtime` |
| `minigo/internal/stdlib/path` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/path` | `minigo/runtime` |
| `minigo/internal/stdlib/png` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/png` | `minigo/runtime` |
| `minigo/internal/stdlib/race` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/race` | `minigo/runtime` |
| `minigo/internal/stdlib/reflect` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/reflect` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/reflect` | `minigo/minireflect` |
| `minigo/internal/stdlib/reflect` | `minigo/runtime` |
| `minigo/internal/stdlib/reflectlite` | `minigo/minireflect` |
| `minigo/internal/stdlib/reflectlite` | `minigo/runtime` |
| `minigo/internal/stdlib/regexp` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/regexp` | `minigo/runtime` |
| `minigo/internal/stdlib/sha256` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/sha256` | `minigo/runtime` |
| `minigo/internal/stdlib/slices` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/slices` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/slices` | `minigo/minireflect` |
| `minigo/internal/stdlib/slices` | `minigo/runtime` |
| `minigo/internal/stdlib/sort` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/sort` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/sort` | `minigo/runtime` |
| `minigo/internal/stdlib/sort` | `minigo/vm` |
| `minigo/internal/stdlib/strconv` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/strconv` | `minigo/runtime` |
| `minigo/internal/stdlib/strings` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/strings` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/strings` | `minigo/runtime` |
| `minigo/internal/stdlib/stringslite` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/stringslite` | `minigo/runtime` |
| `minigo/internal/stdlib/sync` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/sync` | `minigo/internal/stdlib/context` |
| `minigo/internal/stdlib/sync` | `minigo/runtime` |
| `minigo/internal/stdlib/syscall` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/syscall` | `minigo/runtime` |
| `minigo/internal/stdlib/testenv` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/testenv` | `minigo/runtime` |
| `minigo/internal/stdlib/texttemplate` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/texttemplate` | `minigo/runtime` |
| `minigo/internal/stdlib/texttemplate` | `minigo/vm` |
| `minigo/internal/stdlib/time` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/time` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/time` | `minigo/runtime` |
| `minigo/internal/stdlib/time` | `minigo/vm` |
| `minigo/internal/stdlib/unicode` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/unicode` | `minigo/runtime` |
| `minigo/internal/stdlib/unsafe` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/unsafe` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/unsafe` | `minigo/minireflect` |
| `minigo/internal/stdlib/unsafe` | `minigo/runtime` |
| `minigo/internal/stdlib/utf8` | `minigo/internal/hostbridge` |
| `minigo/internal/stdlib/utf8` | `minigo/internal/stdlib` |
| `minigo/internal/stdlib/utf8` | `minigo/runtime` |
| `minigo/internal/testrun` | `minigo` |
| `minigo/internal/testrun` | `minigo/index` |
| `minigo/internal/testrun` | `minigo/internal/testrun/mtesting` |
| `minigo/internal/testrun` | `minigo/resolve` |
| `minigo/internal/testrun` | `minigo/runtime` |
| `minigo/internal/testrun` | `minigo/syntax` |
| `minigo/internal/testrun/mtesting` | `minigo/internal/hostbridge` |
| `minigo/internal/testrun/mtesting` | `minigo/internal/stdlib` |
| `minigo/internal/testrun/mtesting` | `minigo/runtime` |
| `minigo/internal/typedef` | `minigo/bytecode` |
| `minigo/internal/typedef` | `minigo/index` |
| `minigo/internal/typedef` | `minigo/internal/hostbridge` |
| `minigo/internal/typedef` | `minigo/runtime` |
| `minigo/internal/typedef` | `minigo/syntax` |
| `minigo/internal/vet` | `minigo/index` |
| `minigo/internal/vet` | `minigo/pkg/astwalk` |
| `minigo/internal/vet` | `minigo/runtime` |
| `minigo/internal/vet` | `minigo/syntax` |
| `minigo/minireflect` | `minigo/runtime` |
| `minigo/minireflect` | `minigo/syntax` |
| `minigo/pkg/modulewalk` | `minigo/pkg/locator` |
| `minigo/pkg/modulewalk` | `minigo/resolve` |
| `minigo/pkg/modulewalk` | `minigo/syntax` |
| `minigo/repl` | `minigo` |
| `minigo/repl` | `minigo/compile` |
| `minigo/repl` | `minigo/index` |
| `minigo/repl` | `minigo/internal/replhooks` |
| `minigo/repl` | `minigo/pkg/locator` |
| `minigo/repl` | `minigo/pkg/modulewalk` |
| `minigo/repl` | `minigo/resolve` |
| `minigo/repl` | `minigo/runtime` |
| `minigo/repl` | `minigo/syntax` |
| `minigo/resolve` | `minigo/pkg/locator` |
| `minigo/runtime` | `minigo/bytecode` |
| `minigo/runtime` | `minigo/index` |
| `minigo/runtime` | `minigo/internal/execution` |
| `minigo/runtime` | `minigo/internal/namesuggest` |
| `minigo/runtime` | `minigo/internal/spike` |
| `minigo/runtime` | `minigo/special` |
| `minigo/runtime` | `minigo/syntax` |
| `minigo/special` | `minigo/syntax` |
| `minigo/tools/tmpltests` | `minigo` |
| `minigo/tools/tmpltests` | `minigo/internal/testrun` |
| `minigo/vm` | `minigo/bytecode` |
| `minigo/vm` | `minigo/index` |
| `minigo/vm` | `minigo/internal/hostbridge` |
| `minigo/vm` | `minigo/internal/namesuggest` |
| `minigo/vm` | `minigo/internal/process` |
| `minigo/vm` | `minigo/internal/spike` |
| `minigo/vm` | `minigo/runtime` |
| `minigo/vm` | `minigo/syntax` |
| `minigo/x/storybook` | `minigo` |
| `minigo/x/storybook` | `minigo/resolve` |
| `minigo/x/storybook` | `minigo/x/storybook/fixture` |
| `minigo/x/storybook/fixture` | `minigo/runtime` |
| `minigo/x/testkit` | `minigo` |
| `minigo/x/testkit` | `minigo/internal/testrun` |

</details>

## 生成方法のメモ

- import 解析は `go/parser` の `parser.ImportsOnly` を使い、`go list` / `go/types` は使っていない。
- root module `github.com/podhmo/minigo` 配下の directory を対象にし、nested module や fixture 相当の `testdata/`、別 module の `skills/`、examples は除いた。
- これは dependency snapshot であり、package 追加や import 変更で古くなる。`internal/archcheck` の rules とは目的が違い、可視化用の補助資料である。
