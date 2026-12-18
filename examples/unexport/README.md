# unexport — unexport the exported symbols nothing else uses

`unexport` lists the exported package-level funcs, types, vars and consts
of a Go module that no other package of the module refers to, and with
`-w` renames them to their unexported spelling (`HTTPClient` →
`httpClient`, `ID` → `id`) together with every reference inside their
package and the leading word of their doc comment.

```sh
go run ./ -C path/to/module -v        # report, with the reason for every kept symbol
go run ./ -C path/to/module -w        # rewrite
go run ./ -C path/to/module ./pkg/... # consider only some packages (paths relative to the cwd)
go run ./ -ignore ./api/... -w        # never rewrite api/..., but still count its references
go run ./ -ignore-name '^(New|With)'  # never rewrite factory functions and functional options
go run ./ -enum -v                    # keep enum-like types and their constants
```

`-ignore pattern` (repeatable) treats every symbol of the matching
packages as if it carried `//unexport:ignore`: they are neither reported
nor rewritten, while their references to other packages still count and
their exported API still keeps the types it mentions.

`-ignore-name regexp` (repeatable) does the same for the symbols whose
name matches, in any package: `^(New|With)` keeps factory functions and
functional options exported. References to them still count.

## Why the dependencies are never read

Whether `pkg.Foo` is used outside `pkg` is a question about the files that
import `pkg`, and every such file of the main module is in the module.
So the tool parses the module's own files and nothing else:

- the package list comes from `resolve.ScanRepo` (minigo's go.mod-aware
  directory walker): vendor/, testdata/ and `.`/`_` directories are skipped,
  nested modules are told apart by their go.mod, and files are **not**
  filtered by build constraints, so every GOOS/GOARCH/tag variant is seen;
- each file is parsed with `syntax.ParseFile`, and an import counts only if
  its path is exactly the import path of a package of the module. Every
  other import is left as a string: it is never located, so the module
  cache, `go.sum` and a network are not needed;
- `pkg.Name` selectors are attributed with `syntax.LocalScopes`, so a local
  variable shadowing an import name is not a use, and the bound name of an
  unaliased import of a module package is that package's real clause name.

This is the shape `go/packages` cannot take: it type-checks, so it loads
every dependency first. The whole minigo repository (about 1,300 exported
symbols) is analysed in about 0.4 s.

## Enums (`-enum`)

`-enum` treats enum-like constants as public interface: a type with at
least one constant of its own keeps its name, and so do its exported
constants. Membership is decided from syntax alone (nothing is
evaluated, no import is followed). A const belongs to a type `T`
declared in the same package when

- it is declared with `T`: `X T = ...`
- it inherits `T` in its group: `A T = iota; B`
- its initializer converts to `T`, also when repeated implicitly:
  `X = T("google")`, `X = T(iota); Y`
- its initializer combines a member of `T` with untyped operands:
  `C = B + 1`, `Micro = 1000 * Nano`

The same membership drives `-api`'s rule that the constants of a kept type
keep their names. On this repository it recognises every exported type
that `inspect.EnumMembers` reports (and also `X = T(iota); Y`, which
`EnumMembers` misses: podhmo/minigo#1540).

## Test files

Every `_test.go` file is read, in the module, vendor/ and nested modules:

- an external test package (`package foo_test`) is another package, so
  its `foo.X` keeps X exported; the `export_test.go` idiom is covered
  this way, and so is a symbol only another package's tests use;
- an in-package test file (`package foo`) is part of foo: its references
  do not keep a symbol, and they are rewritten along with it;
- exported declarations of test files are candidates too, except
  functions starting with `Test`, `Benchmark`, `Example` or `Fuzz`.

## vendor/

vendor/ is never rewritten and never treated as part of the module, but a
vendored dependency can import the main module back. Every vendored file's
import block is parsed, and only a file that imports a package of the
module is parsed in full and scanned for references.

## What keeps its name

Run with `-v` to see the reason for each symbol:

| reason | why |
|---|---|
| used by / dot-imported by another package | the point of the tool; external tests (`package x_test`) and the `export_test.go` idiom count |
| used by vendor/… or a nested module | see above; `-nested=false` stops reading nested modules |
| an enum type / a value of the enum T (`-enum`) | see Enums above |
| appears in the exported API of X | `-api` (default on): a type that a kept exported func, var, type or method mentions stays exported, and so do the constants of a kept type; packages under `internal/` and package `main` are exempt |
| embedded as a struct field | the field name would change, and a selector on it from another package needs type information to see |
| declared in / referenced from a generated file | regeneration would undo the edit |
| named by `//go:linkname`, cgo `//export`, `//go:generate` | the name is spelled in a directive |
| marked `//unexport:ignore` / in a package excluded by `-ignore` / matched `-ignore-name` | on a declaration, its group, its line comment, or above the package clause for the whole file — for API meant for importers outside the module |
| already declared / an import name / a keyword / shadows a predeclared identifier / a local would capture a reference / two names lower to the same spelling | the rename would not compile or would change meaning |
| appears as a composite literal key of unknown type | `T{Foo: 1}` is a field when `T` is a struct and a reference when it is a map; names declared in the module are followed to tell them apart, but a type from another module is not read |

## Limits

- Only the main module is rewritten. References from outside the
  repository (other modules importing a library) are invisible: mark such
  API `//unexport:ignore`, or limit the run with package patterns.
  Rewriting several modules at once is future work.
- Methods and struct fields are not considered. Telling `x.Foo` apart
  needs the type of `x`, i.e. type information.
- Reflection by name (`reflect`, `text/template`, `plugin.Lookup`) on
  top-level symbols is not seen.
- Files are parsed by the `go/parser` of the toolchain the tool is built
  with: a module using newer syntax needs a tool built with that release
  (`GOTOOLCHAIN=go1.27.3 go build`). A file that does not parse aborts the
  run, except in vendor/ and nested modules, where an import of the module
  keeps every exported name of the imported package.
- Unexporting can leave code unused; run `staticcheck` (U1000) afterwards.

## Tests

`go test ./...` runs the tool over [testdata/app/in](testdata/app/in), a
module with a vendored dependency that imports the module back and a
nested module, and compares the `-v` report with
[testdata/app/report.golden](testdata/app/report.golden) and the rewritten
tree with [testdata/app/want](testdata/app/want). `go test ./... -update`
rewrites both. The rewritten fixture builds and passes `go vet` with
`-mod=vendor`.
