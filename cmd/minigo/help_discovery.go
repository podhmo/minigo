package main

// discoveryHelp is the offline router for inventory and documentation lookup.
// Keep it a router: exact API shape belongs to go doc, not this text.
const discoveryHelp = `discovery:

Do not memorize minigo API inventories; query the current installation.

Go embedding API:
  go doc github.com/podhmo/minigo
  go doc -all github.com/podhmo/minigo
  go doc github.com/podhmo/minigo.Engine

script-facing inspect declarations (repository copy):
  go doc github.com/podhmo/minigo/inspect
  go doc -all github.com/podhmo/minigo/inspect

CLI and live session state:
  minigo help [topic]
  minigo repl, then :help / :ls / :doc / :comp

The operator guide for cold-start agents lives in the repository at
skills/minigo-agent-guide/. It explains task selection, the host/source
boundary, traps, and when to read the deeper Japanese design docs in
docs/ja/. Use go doc for exact signatures; use the guide references for
semantics and pitfalls that signatures cannot express.

Failure workflow: classify a failure as script panic, runtime trap, host
error, or policy rejection before changing code. For a missing host symbol,
consider Bind/gen-intrinsics or --src. For syntax behind a bound package,
use inspect.SourceOf. For a nested-module directory ref, run minigo inside
the owning module.
`
