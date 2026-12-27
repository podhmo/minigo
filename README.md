# minigo

An embeddable interpreter for a large subset of Go, compiled to bytecode
and executed on a lazy stack VM — packages are located, indexed, and
initialized on demand as the script's execution reaches them.

```go
e := minigo.NewEngine(".")
v, err := e.Run(ctx, "./script", "Main") // dir, file, or import path + entry func
```

- lazy per-function compilation: packages are indexed up front, each
  function is compiled to bytecode only when execution reaches it
- scripts are valid Go, verifiable with `gopls`/`go vet`; the compiler
  still never fails — unimplemented constructs emit a trap that fires
  only if execution reaches them, so everything else still runs
- special forms ("quoted Go"): ordinary Go calls dispatch by canonical
  symbol identity to host handlers that receive the call's syntax
  instead of evaluating it — stub packages keep DSL scripts typed and
  gopls-friendly (`examples/convert-define`, `examples/task-run`)
- host boundary: Go values box with reflective method dispatch; stdlib
  intrinsics (`fmt`, `strings`, `os`, `encoding/…`) bind as packages
- generics: monomorphize-on-use, including the Go 1.26/1.27 deltas —
  `new(expr)`, self-referential constraints, generic methods,
  promoted-field literal keys, generalized func-type inference
- introspection: `minigo/inspect` exposes packages, decls, type
  expressions and values to scripts; the REPL has `:cd`/`:ls`/`:pin`
- speed is a non-goal: the lazy-VM design favors implementation
  simplicity and coverage over runtime performance
- concurrency, best-effort: `go` statements, channels, and `select`
  run on host goroutines — enough for typical scripts to work, not a
  faithful model of Go's concurrency; see `TODO.md` for the gaps

## Installation

Install the CLI:

```sh
go install github.com/podhmo/minigo/cmd/minigo@latest
minigo help
```

Use the embedding library from inside a consumer module:

```sh
go get github.com/podhmo/minigo@latest
```

A `minigo` CLI is included (`./cmd/minigo`). `minigo help` prints the
command inventory and `minigo help <command>` prints details. See
`docs/sketch/plan-minigo-vm.md` for the design, `TODO.md` for current
coverage and remaining gaps, and
[`examples/task-run`](https://github.com/podhmo/minigo/tree/main/examples/task-run)
for an embedding example and
[`examples/convert-define`](https://github.com/podhmo/minigo/tree/main/examples/convert-define)
for a DSL tool built on special forms. [docs/public-api.md](docs/public-api.md)
defines which packages are product/support APIs, experimental `x/` APIs, or
unstable implementation surfaces.

For `minigo run` and the shorthand form, the CLI propagates script exits:
success and `os.Exit(0)` exit 0, a script panic exits 2, a runtime trap exits
3, and `os.Exit(N)` exits N. Other run failures exit 1; usage errors also exit
2. `minigo test` follows `go test` and exits 1 for a non-PASS result.

## Support

For v0.1.x, the CI matrix is the authoritative support matrix. Platforms or
toolchains not continuously exercised in CI are best-effort. CLI use and
embedding share the same support matrix.

## Agent and operator guide

[`skills/minigo-agent-guide/`](https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide)
is the canonical operator-oriented guide for using the CLI, embedding the
engine, choosing between host bindings and source interpretation, and
diagnosing traps. It deliberately avoids copying API inventories: query exact
exported API shape with `go doc` (for example
`go doc github.com/podhmo/minigo` or `go doc -all github.com/podhmo/minigo`),
CLI behavior with `minigo help`, and live REPL visibility with `:ls`/`:doc`.
The deeper Japanese design notes linked from the guide are the canonical
rationale in [`docs/ja/`](https://github.com/podhmo/minigo/tree/main/docs/ja).
The guide and examples are linked rather than embedded in the `minigo` binary;
[`examples/`](https://github.com/podhmo/minigo/tree/main/examples) remains the
canonical implementation-shape catalog.

## Executable scripts

A single-file script can use the shell-compatible prologue known from
`gorun`-style launchers:

```go
///usr/bin/env minigo "$0" -- "$@"; exit
package main
```

The first line is a Go comment, while a shell that falls back to
interpreting the file executes minigo with the script path. Make the file
executable and keep `minigo` on `PATH`:

```sh
chmod +x script.go
./script.go a b
```

The `--` is part of the contract: arguments after it become the script's
`os.Args[1:]` (and `os.Args[0]` is the script path). Without `--`, those
arguments are parsed as minigo's own positional arguments and flags —
for example, `./script.go --help` prints minigo's help instead of running
the script.

## REPL

`minigo repl` is an interactive session over a scratch `<repl>` package.
Each line is a top-level declaration or a statement list; a trailing
expression prints its value. Names introduced by `:=`, `var`, and `const`
persist as globals across lines.

```
>> import "fmt"
>> fmt.Println("hello")
hello
(6, <nil>)
>> import "./sub"
>> sub.Greet("bob")
hi bob
```

Imports are ordinary Go syntax — `import "path"`, `import name "path"`,
`import . "path"`, `import _ "path"` — resolved by the same module rules
as `minigo run` (below), plus `./dir`/`/abs/dir` conveniences that load a
directory eagerly and bind the package's declared name (`import "./odd"`
on a dir declaring `package oddpkg` binds `oddpkg`).

Inside the session, `:help` lists the meta commands: `:cd <ref>` /
`:cd -` scope-switches into a package (unexported names included),
`:ls [ref]` lists top-level decls, `:pin` / `:unpin` monkey-patch the
entered package's globals, `:reset` clears the session, `:exit` quits.

## Binding host packages

`Engine.Bind` registers a compiled Go package so scripts importing its
path call the real code instead of interpreting source. Symbols may be
plain Go values — functions are wrapped with `minigo.WrapFunc`, other
values convert with `minigo.ValueOf`:

```go
e.Bind("github.com/yuin/goldmark-alert", map[string]runtime.Value{
	"NewParser":       alert.NewParser,
	"NewHTMLRenderer": alert.NewHTMLRenderer,
}, minigo.BindAs("alert")) // the declared name differs from the path
```

`WrapFunc` turns a trailing `error` result into a failure of the call, which
stops the script. To let scripts write `v, err := pkg.F()` as in Go, wrap the
function with `minigo.WrapFuncResults("pkg.F", pkg.F)`.

Go cannot enumerate a package's members at run time, so the map lists the
symbols scripts use. To bind every exported member, generate the table:
`minigo gen-intrinsics -output <dir> <pkg>` writes `<dir>/<path>/install.go`
with a `Bind(*minigo.Engine)` function. Generated tables use
`WrapFuncResults`.

## Running script tests from Go

`x/testkit` exposes the same test runner as `minigo test` to applications
embedding minigo. `Options.Setup` runs once before the target package
initializes, so a small native Go test can install application host bindings
or source replacements and then use the runner's tagged-test discovery,
isolation, reporting, and timeout behavior:

```go
func TestStories(t *testing.T) {
	err := testkit.Run(t.Context(), testkit.Options{
		Dir:    ".",
		Out:    os.Stdout,
		Tagged: "story",
		Setup: func(e *minigo.Engine) error {
			e.Bind("modernc.org/sqlite", nil) // blank-imported driver package
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}
```

## Import resolution

Package loading follows the Go module on disk — there is no `go list` and
no downloading. `NewEngine(startDir)` walks up from `startDir` to the
enclosing `go.mod` (or `go.work`) and resolves each import as:

1. `replace` directives in that `go.mod`
2. the current module's own path
3. `GOROOT` for the standard library
4. `go.mod` `require` entries, mapped into `GOMODCACHE`
   (`go mod download` must have populated it already)

Scripts that use minigo's own stub APIs import their real module paths
(for example `github.com/podhmo/minigo/inspect`) and keep
`github.com/podhmo/minigo` in the script module's `go.mod`, so `go doc`,
gopls, and vet resolve the same paths as the engine.

The module context is fixed at engine creation, so run minigo from
inside the target module — e.g. `cd mymodule && minigo run .` — not from
a different module's tree. A directory ref never retargets the context:
`minigo run ./sub` from a parent module is rejected when `./sub` has its
own `go.mod`; use `cd ./sub && minigo run .` instead, or import the
nested module as a dependency. Named `.go` files keep `go run file.go`
semantics in the current context. External module source is interpreted
like any other package; what still traps is cgo and `unsafe`-dependent
internals (e.g. `reflect`'s `internal/abi` init).

### Currently unsupported

- **cgo** — `import "C"` is rejected at load
  (`cgo is not supported: import "C"`)
- **most `unsafe.Pointer` reinterpretation** — a pointer that stays a view
  of memory as another type traps (e.g. `reflect`'s `internal/abi`
  internals). What works: `reflect.NewAt` on a script variable's address,
  pointer arithmetic that reaches a field or an element, a view read at
  once, `*(*T)(unsafe.Pointer(&x))`, between strings, byte slices, their
  headers and numbers, and a number written at once through such a view,
  `*(*uint64)(unsafe.Pointer(&b[0])) ^= k`
- **system calls through `golang.org/x/sys/unix`** — every call traps, except
  the one that asks whether a file descriptor is a terminal
- **source-interpreted `net/netip`** — the bound `netip` package works,
  but `--src net/netip` is unsupported: its `unique.Make`-based
  initialization depends on compiler intrinsics and unsafe reinterpretation
- **script-declared types inside host code** — a host function that takes
  `any` cannot see a type the
  script declares, because reflect cannot mint one: a `type N int` value
  arrives as its basic type (`int`), a slice of script structs as
  `[]interface {}`, and a script struct as a field/method map, so
  host-side `%T`, `{{.}}` and the script type's own methods (`String`)
  do not apply. Basics, bound host types and slices/arrays/maps of them
  keep their Go type. minigo's own intrinsics (`fmt`, `reflect`,
  `encoding/json`, ...) see the script type as usual, and so do the values
  that `text/template` and `html/template` print. A script func
  registered through `template.FuncMap` gets its arguments converted
  back to its declared parameter types before it runs, but the
  template engine itself still cannot check them (the mismatch error
  comes from the func call) or see a named result's type (`%T` of a
  `func(int) Level` result prints `int`)
- **some statically invalid comparisons** — `==`/`switch` trap many
  named-type mismatches, but interface method result types can still be
  opaque. For example, `f.Tag == s` with `f` from
  `reflect.TypeOf(T{}).Field(0)` and `var s string` evaluates in minigo
  where gc rejects the `reflect.StructTag`/`string` comparison; full
  interface-method result typing is post-v0.1 work ([#724](https://github.com/podhmo/minigo/issues/724))
- **sharing backing arrays with host maps and slices** — a host map or
  slice the embedder hands in (`http.Header`, `url.Values`, `net.IP`) is
  written in place (`h["X"] = v`, `h["X"][0] = v`, `ip[0] = 9`), but a
  value read out of it is a script copy and a value stored into it is a
  host copy: `a := h["X"]; a[0] = v`, `sort.Strings(h["X"])` or
  `s := []string{"a"}; h["X"] = s; s[0] = "b"` do not reach the other
  side as they would in Go, and the stored slice's capacity is not kept.
  The same holds for a host named slice handed to something that wants
  a plain script slice: `b := []byte(ip); b[0] = 9` and a callee writing
  into its `...byte` parameter after `f(ip...)` leave `ip` alone, where
  `append`, `copy`, `slices.Sort`/`Reverse`/`Delete`, `sort.Slice` and
  `ip[:n]` act on the host backing

Smaller gaps shift as work lands — see `TODO.md` for the live list.

### Performance notes

Speed is a non-goal, but one pattern is worth knowing: script `[]byte`
values use a compact byte backing, so `os.ReadFile` no longer allocates
one boxed value per byte. Element-wise script loops still run at
interpreter speed. When a large file is only used as text, `os.ReadFile`
followed by `string(b)` is the direct fast path; streaming through
`io.Copy`, `strings.Builder`, `bytes.Buffer` or `bufio` remains useful
when the input should be consumed incrementally rather than held as one
file-sized byte slice.

To see where a slow script spends its time, profile it:

```shell
minigo run --scriptprofile script.pprof ./tool -- args...
go tool pprof -top -lines script.pprof   # script functions and lines
```

See [docs/profiling.md](./docs/profiling.md) for what the samples mean,
the interpreter profiles (`--cpuprofile`, `--memprofile`), and the
embedding API.

## Provenance

This repository is a reboot of [`minigo2/`](https://github.com/podhmo/go-scan/tree/main/minigo2)
from `github.com/podhmo/go-scan` (main @ `87cffe1`). It was copied file-wise
(no git history) and renamed `minigo2` → `minigo`; the only carried
dependency is a vendored subset of go-scan's `locator` in `pkg/` (see
`pkg/SOURCE.md`). The earlier tree-walking interpreter that used to live
here was removed.
