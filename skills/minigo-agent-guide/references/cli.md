# minigo CLI

Use `minigo help` and `minigo help <topic>` as the command reference rather
than relying on copied command inventory. `minigo help discovery` is the
built-in router for go doc, REPL discovery, and the agent guide. Use this
reference for the judgment needed to choose between the CLI and embedding APIs.

Deeper design background (Japanese): [docs/ja/minigo-engine.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-engine.md),
[docs/ja/minigo-architecture.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-architecture.md), and the
[README](https://github.com/podhmo/minigo/blob/main/README.md).

## Choose the CLI or embedding

Use the CLI when the host process can be `minigo` itself: one-off script
execution, internal script tests, interactive discovery, or a generated
binding check. Use embedding when the application needs to own the host
boundary: application-specific `Bind` values, output capture, sessions,
source replacement, policy decisions, or repeated controlled execution.

The CLI cannot register arbitrary application-specific host APIs. If a
script needs those APIs, treat the CLI only as a repro or inspection tool
and embed `minigo.Engine` in the real application. See
[embedding.md](embedding.md).

A minimal runnable script keeps ordinary Go syntax:

```go script
package main

import "fmt"

func Main() {
	fmt.Println("hello from minigo")
}
```

Run it with `minigo run ./main.go Main` from the script's module. Exact ref
and entry-function rules belong to `minigo help run`.

## Tests

`minigo test` is for internal script tests run by the CLI. Its help text is
the compatibility contract: it intentionally implements only part of the
`go test` and `testing.T` surface.

To shorten the edit loop:

- `--changed-since <rev>` runs only the packages that changes since a git
  revision affect. Use `HEAD` for what is not committed.
- a package that passed is not run again while what it read is unchanged; its
  output is marked `(cached)`. Pass `-count 1` when the test depends on
  something `minigo help test` lists as not tracked, such as the clock.

## Checking without running

`minigo vet <dir>` reports names and package members that would trap once a
run reaches them. It does not check types, fields, methods or test files, so
a clean result does not replace `go vet` or the tests.

When embedding script tests in an application, query the Go API instead of
shelling out by habit:

```sh
go doc github.com/podhmo/minigo/x/testkit
```

## Finding declarations

`minigo inspect` looks up Go declarations by name, so there is no need to
read whole files or to match declarations with a regexp:

```sh
minigo inspect symbols Resolver      # where is it declared?
minigo inspect outline ./resolve     # what does this package declare?
minigo inspect def Engine.Run        # doc comment and source
minigo inspect doc strings.Builder   # signature, doc, and minigo's binding
minigo inspect refs Engine.Run       # where is it used?
minigo inspect impl io.Reader        # which types here implement it?
```

It reads syntax only and also works on code that does not build. It does not
rename; use gopls for that. `refs` and `impl` list what they could not
resolve as undecided: check those places before changing a declaration. For a
method, `refs` lists the calls through an interface after the direct ones.
`doc` marks a
member that Go has but minigo does not bind, which `go doc` cannot show.
Before changing a function, run `def` and `refs` on it together, then look up
only the declarations its body makes you ask about. Many tests do not call
the function directly, so a short list of tests in `refs` is not all of them.
Read the notes on stderr before concluding that something does not exist.

A script asks the same questions with `inspect.SearchIn(dir)`, whose `Refs`
and `Impl` return the results as values to filter and combine.

## Discovery

For live visibility, prefer the REPL's actual session state over static
assumptions. `minigo help repl` and the REPL's own `:help` list the current
commands. In particular, documentation lookup and minigo visibility are
different operations: Go documentation can describe a member that the
current host binding does not expose.
