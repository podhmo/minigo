package main

// overviewHelp is the top-level command router shown by minigo help.
const overviewHelp = `minigo runs Go source lazily, without a build step.

usage:
  minigo run <ref> [Func] [flags] [-- script args...]    run one function
  minigo run file.go... [Func] [flags] [-- script args...]
  minigo <ref> [Func] [-- script args...]                  shorthand for run
  minigo repl                                             interactive exploration
  minigo test [dir] [flags]                               run internal script tests
  minigo vet <ref> [--special import/path.Sym]...         check stub registration
  minigo gen-intrinsics -output <dir> <ref>...            generate host bindings
  minigo version                                          print build version
  minigo help [topic]                                     command details

<ref> is a package directory (., ./dir, /abs/dir) or an import path
resolved from the current directory's module. A directory ref that
crosses into a nested module is rejected; run inside the owning module
instead. Named .go files keep go run file.go semantics.

Run 'minigo help <command>' or 'minigo <command> -h' for details.
Use 'minigo help examples' for small end-to-end examples, 'minigo help env'
for environment variables, and 'minigo help discovery' for API discovery.
`
