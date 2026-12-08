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

The operator guide for cold-start agents is not embedded in this binary.
Its canonical copy is:
  https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide

Useful companion material:
  examples:            https://github.com/podhmo/minigo/tree/main/examples
  Japanese design docs: https://github.com/podhmo/minigo/tree/main/docs/ja

Inside a repository checkout those are skills/minigo-agent-guide/,
examples/, and docs/ja/. Use go doc for exact signatures; use the guide
references for semantics and pitfalls that signatures cannot express.

Failure workflow: classify a failure as script panic, runtime trap, host
error, or policy rejection before changing code. For a missing host symbol,
consider Bind/gen-intrinsics or --src. For syntax behind a bound package,
use inspect.SourceOf. For a nested-module directory ref, run minigo inside
the owning module.
`
