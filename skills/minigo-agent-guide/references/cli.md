# minigo CLI

`minigo help` and `minigo help <topic>` are the command reference. Keep
exact command syntax, flags, REPL commands, and examples there instead of
copying them into this file. `minigo help discovery` is the offline router
for go doc, REPL discovery, and the agent guide. This reference keeps only
the judgment needed to choose between the CLI and embedding APIs.

Canonical Japanese background: [docs/ja/minigo-engine.md](https://github.com/podhmo/minigo/blob/main/docs/ja/minigo-engine.md),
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

When embedding script tests in an application, query the Go API instead of
shelling out by habit:

```sh
go doc github.com/podhmo/minigo/x/testkit
```

## Discovery

For live visibility, prefer the REPL's actual session state over static
assumptions. `minigo help repl` and the REPL's own `:help` list the current
commands. In particular, documentation lookup and minigo visibility are
different operations: Go documentation can describe a member that the
current host binding does not expose.
