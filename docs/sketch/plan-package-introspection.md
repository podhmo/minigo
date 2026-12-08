# Plan: package objects / symbol introspection

Status: design draft (supersedes the "Future works" note in plan-minigo-vm.md)

Goal: a script-facing view over the package world — packages, their
files, imports, and declarations — that works **as syntax, not as
evaluated values**. Two clients share one capability surface:

- **Scripts** import a bound stub package (`github.com/podhmo/minigo/inspect`,
  gopls-friendly `panic("minigo intrinsic")` bodies, like `host`).
- **The REPL** accesses the same machinery implicitly: `:cd <ref>`
  changes the ambient package (pseudo dot-import), `:ls` enumerates
  the current package's members.

## Motivation: the SSOT schema file

The driving use case is a *schema* file — one file with many imports
(e.g. `db` types) containing the struct definitions of record. The
existing tools each lose something:

- `go/packages`/`go/types` loads the whole transitive import graph
  eagerly just to answer "what fields does this struct have" — and is
  banned here anyway.
- Raw `go/parser` reaches the same decls but at AST granularity:
  hand-walking `*ast.GenDecl`/`TypeSpec`/`Field`/`StarExpr` is
  tedious and error-prone.
- Runtime `reflect` gives clean field iteration but has already lost
  filenames, positions, doc comments, and the declaring package.

The inspect surface sits in the gap: decl-granular views (one level
above raw AST), positions/docs preserved via the FileSet, and
**laziness as the headline property** — `SymbolID` on a `db.User`
field type resolves to `{db, User}` through the file's import table
*without loading db at all*; `Resolve` costs exactly one package
(parse+index, still no init, still no compile). Following a field
type across packages pays for exactly the packages actually touched.

## Why syntax-level, not value-level

The headline use is browsing structure: a `Symbol` naming a struct
type should hand back its *declared* fields — names, type
expressions, tags, doc comments — without ever running package
initializers. Everything needed already exists at index time:

- `index.Decl` carries `Kind`, `Name`, `Spec` (ast), `Gen`, `Func`,
  `File`, `Pos`.
- `syntax.File` carries `Imports` (`Path`, `Alias`, `LocalName()`) and
  the parsed `*ast.File` (comments enabled, so `Doc()` works).
- `runtime.SymbolID{PackagePath, Name}` is the canonical identity,
  reused from special forms / vet.

So the API's core layer never materializes and never initializes —
it reports declarations as declared.

## Layers

| Layer | Entry points | Cost | Side effects |
|---|---|---|---|
| index | `PackageOf`, `DirOf`, `FileOf`, `Current`, `Decls`, `Files`, `Imports`, `OwnerOf`, `PathOf`, `SymbolIDOf`, `Standard` | locate + parse + index | none |
| syntax | `Doc`, `Pos`, `Fields`, `Methods`, `Signature`, `TypeExpr` views, `Children`, `UnWrap`, `UnRef`, `Origin`, `SymbolID`, `Resolve`, `SameType`, `UsedSymbols`, `Comments`, `AST` | AST reads + import-table lookup | none |
| value | `Value`, `TypeOf`, `Kind` | materialize | `Value` on var/const runs `EnsureReady` (package init) |

The value layer is deliberately a small, explicit annex — reaching a
`var`/`const` member must be an opt-in (`Value`) because it may run
init side effects. `TypeOf`/`Kind` materialize decls only
(functions and typedefs are init-free even under the default
`GoCompatibleInit`). `Methods` returns *decl* views from
`TypeDeclInfo.Methods` — index-level, not the materialized method set.

## Script API sketch

```go
import "github.com/podhmo/minigo/inspect"   // stub package; engine binds intrinsics

// package access — locators on the left, symbol handles on the right
p := inspect.PackageOf("strings")           // fake import: loadPath -> Indexed
q := inspect.DirOf("./app")                 // dir entry point
f := inspect.FileOf("./schema.go")          // single-file package (Engine.LoadFile)
p2 := inspect.OwnerOf(strings.Contains)     // symbol -> the "strings" package
self := inspect.Current()                   // caller's *runtime.Package

inspect.PathOf(strings.Contains)           // -> "strings"
inspect.SymbolIDOf(source.SrcUser)         // -> {model.Path, "SrcUser"}
s := inspect.SymbolOf(dst.DstUser)         // value -> decl view (see below)

inspect.Name(p) / Path(p) / Dir(p) / State(p)
inspect.Standard(p)                 // bool — inside GOROOT (PackageMeta.Standard)
inspect.Decls(p)                    // []Symbol — top-level decls, index-level,
                                    // no init; Decls(f) filters to one file;
                                    // methods are NOT included (see Methods)
inspect.Methods(p)                  // []Symbol — every method decl, flat,
                                    // source order; Methods(f) one file,
                                    // Methods(typeDecl) per type
inspect.Symbol(p, "Contains")       // one decl
inspect.Files(p)                    // []File{Name, Imports[{Path, Name, Pos}], Doc}
inspect.Imports(f)                  // the file's own import table
inspect.Comments(f)                 // []Comment — every // or /* */ comment in
                                    // source order; Free marks the comments no
                                    // decl claims (inside bodies, floating
                                    // between decls) — the ones Doc cannot reach
inspect.SymbolID(s)                 // {PackagePath, Name}

// syntax layer — s is a Symbol (decl view)
inspect.Kind(s)                     // "func"|"method"|"var"|"const"|"type"|"host"
inspect.Doc(s); inspect.Pos(s)      // doc comment text; "file.go:12:6"
inspect.Fields(s)                   // struct type -> []Field
inspect.Methods(s)                  // type decl -> []Symbol (method decls)
inspect.Signature(s)                // func/method -> {Recv, Params, Results}
inspect.TypeParams(s)               // generic decl's type parameter fields
inspect.Def(s)                      // type decl -> its declared TypeExpr
inspect.AST(s)                      // the raw AST anchor, plainly — *ast.FuncDecl
                                    // for funcs/methods, the decl's own spec
                                    // (*ast.TypeSpec, *ast.ValueSpec) for
                                    // type/var/const; fields and methods
                                    // resolve through the host reflect facade;
                                    // host symbols trap
```

`Field` is a view over `*ast.Field` + the declaring file:

```
Field{ Names []string, Type *TypeExpr, Tag string, Doc string, Embedded bool, Pos }
TypeExpr{ Text string /* format.Node */, Kind string /* "Ident", "SelectorExpr",
          "StarExpr", "ArrayType", "MapType", "ChanType", "FuncType", ... */ }
inspect.Children(te)  // []TypeExpr — drill into composite exprs:
                      // []*db.User -> *db.User -> db.User
inspect.UnWrap(t)     // peel one declared-type layer: a newtype's
                      // underlying TypeExpr; other shapes pass through
inspect.UnRef(t)      // strip one pointer layer: *T -> T
inspect.Origin(t)     // chase the whole declared chain: pointers AND
                      // type transitions — a newtype counts as one step
                      // (type A B -> B), an alias (type A = B) is
                      // transitive. Terminates on the base decl:
                      // Origin(x) == x at the end of the chain
inspect.SymbolID(te)  // Ident/SelectorExpr -> SymbolID via the *declaring*
                      // file's import table (not the caller's)
inspect.Resolve(te)   // SymbolID -> Symbol (decl) — follow types across packages
inspect.UsedSymbols(f) // []SymbolID — every imported member the file
                       // references (SelectorExpr on an import-local name);
                       // "what does this schema file depend on" in one call
inspect.SameType(a, b) // structural equality over TypeExpr trees:
                       // Ident/SelectorExpr compare by SymbolID,
                       // composite exprs compare Kind + Children —
                       // "does this src/dst field need a Map entry"
inspect.Value(p, name) // runtime value; may run init (var/const)
inspect.TypeOf(s)      // *TypeDef for a type symbol (materialize, no init)
```

`Fields → TypeExpr → Children/SymbolID → Resolve → Symbol → Fields`
lets a script walk a decl graph across packages in purely syntactic
terms — e.g. a `[]*db.User` field: `Origin` jumps straight to the
`db.User` decl (pointer + selector resolved in one step).

## Symbol → package, value → decl

The dual direction matters as much: in a script, `import "strings"`
is real Go — gopls completes `strings.Contains` — so the handle you
*type* is a member reference, and `inspect` turns it back into the
package/syntax world:

```go
import "strings"
import "github.com/podhmo/minigo/inspect"

p  := inspect.OwnerOf(strings.Contains)    // *runtime.Package
id := inspect.SymbolIDOf(x.Method)          // works on METHODS too
s  := inspect.SymbolOf(x.Method)            // -> method decl view
inspect.Fields(inspect.SymbolOf(dst.DstUser)) // IDE-completed value -> Fields
// s.Package is also a field on the Symbol view — SymbolOf(x).Package
```

Mapping by value kind:

| Value | `OwnerOf` | `SymbolOf` |
|---|---|---|
| `*ImportRef` / `*Package` | Materialize / self | — |
| `*Function`, `*Closure` | `Fn.Pkg` | func decl (index lookup) |
| `*BoundMethod` | `Fn.Pkg` | method decl via `TypeDeclInfo.Methods` |
| `*TypeDef` | `Pkg` | type decl via `Types` — see Go-validity note |
| `*Struct` (instance) | `Def.Pkg` | its `Def`'s type decl |
| `*BuiltinFunc` | new `Pkg` field stamped at `Bind` | Kind "host" pseudo-symbol — `Signature`/`Pos` recovered via `Target` (below) |
| `*GoValue` | `reflect.TypeOf(V).PkgPath()` → bound package | — |

Locator vs symbol access use different names deliberately
(`PackageOf` takes a path string; `OwnerOf` takes a value) — the
symbol->package direction keeps its own name rather than overloading
`PackageOf` on argument type. Every `Symbol` view also carries a
`Package` field back to its owning package, so `SymbolOf(x).Package`
is the idiomatic chain.

Note the Go wart this escapes: real Go can recover a function's
package via `runtime.FuncForPC(reflect.ValueOf(f).Pointer())`, but a
method *value*'s PC is a wrapper thunk — methods are unreachable that
way. In minigo `BoundMethod` keeps the declaring `*Function`, so
`SymbolOf`/`OwnerOf` cover methods for free. The same luck applies to
struct *instances*: `runtime.Struct.Def` points back at the declaring
`TypeDef`, so `OwnerOf(u)` on `u := model.SrcUser{...}` recovers
"myapp/model" — reflect on a Go value can't do that (the type name
survives only as a string, the file/decl is gone).

Go-validity note: `inspect.OwnerOf(strings.Contains)` and
`inspect.OwnerOf(u)` are valid Go expressions, but
`inspect.OwnerOf(model.SrcUser)` — passing a bare type name — is not
valid Go (a type is not an expression). It still parses and works in
minigo (evaluates to the `*TypeDef`), and it is kept as a minigo
extension because it is convenient — but scripts that must compile as
real Go should pass instances (`SymbolOf(model.SrcUser{})`) instead.

Cost caveat: evaluating `pkg.F` runs normal member semantics — under
the default `GoCompatibleInit`, a source package's init fires on first
member access. `SymbolOf` is the convenience bridge when you already
hold the value; for init-free decl access use `inspect.Symbol(pkg,name)`.

## Consumer story: scaffolding generation (convert-define)

The concrete dream: a minigo script that emits the *definitions*
file `examples/convert-define` expects — pairing decls across two
packages by name and printing Go fragments. The inspect layer covers
each step:

```go
src := inspect.PackageOf("myapp/model")     // e.g. db models
dst := inspect.PackageOf("myapp/api")       // e.g. DTO structs

for _, s := range inspect.Decls(src) {
    if s.Kind != "type" { continue }
    d := pairFor(s, inspect.Decls(dst))    // script-side rule:
                                           // name match, suffix strip, ...
    if d == nil { continue }
    emitConvertHeader(s, d)                // SymbolID -> qualified refs:
    // "func(c *define.Config, dst *api.DstUser, src *model.SrcUser)"
    for _, f := range inspect.Fields(s) {
        g := findField(inspect.Fields(d), f.Names[0])
        if g == nil {
            emit("// no counterpart: src.%s %s", f.Names[0], f.Type.Text)
        } else if !inspect.SameType(f.Type, g.Type) {
            // SymbolID.PackagePath of both sides -> needs a converter
            emit("\tc.Convert(dst.%s, src.%s, /*conv*/)", g.Names[0], f.Names[0])
        } // same name + same type -> auto-mapped, emit nothing
    }
}
```

What codegen needs and gets: field names/tags (`Field`), declared
type spellings (`TypeExpr.Text`), canonical references for building
the output file's import block (`SymbolID.PackagePath` + a chosen
alias), and same-type detection (`SameType` on SymbolIDs, not text —
two files spell `db.User` differently). The script writes the result
with the existing `os.WriteFile` intrinsic, so the whole pipeline is
`minigo run ./tools/genconv`.

The REPL workflow is the same pipeline interactively: `:cd myapp/model`,
`:ls`, drill `inspect.Fields`, prototype the pairing rule, then bake
it into the script.

## Return-shape decisions

- View structs (`Symbol`, `File`, `Field`, `TypeExpr`) are
  boxed as `*runtime.GoValue`: exported field access already works via
  the existing reflective member dispatch, and internals (raw
  `ast.Node`s) stay out of the FFI — `TypeExpr` keeps `ast.Expr` +
  declaring file as hidden context for `SymbolID`/`Resolve`/`UnWrap`/
  `UnRef`/`Origin`.
- `PackageOf`/`DirOf`/`FileOf`, `Current`, `OwnerOf`, `Value`/`TypeOf`
  return real runtime values (`*runtime.Package`, `*TypeDef`,
  `*Function`, `*runtime.SymbolID`-shaped struct) — they compose with
  everything a script can already do (`p.Sym`, `f(args)`, `T{...}`).
- Accept `*runtime.ImportRef` anywhere a package is expected, so
  `p := fmt; inspect.Decls(p)` works on a source import.

## Bound packages

`Bind`-registered packages have no index and *shadow* source loading
(`PackageOf("strings")` returns the bound package, not GOROOT
source — same as execution). `Decls` falls back to `Globals.Names()`
yielding `Kind:"host"` symbols, so bound stdlib intrinsics
introspect as the same object shape as source packages.
`inspect.Standard(p)` reports the `PackageMeta.Standard` flag.
Reaching a bound-shadowed package's real source is out of scope
(a `SourceOf` bypass could be added if it turns out to matter).

A bound `Fn` is an anonymous `func([]any)` adapter, so the real
signature is unrecoverable from the bound value itself — and a PC
taken on the adapter resolves to the closure's own symbol, not the
target's. `BuiltinFunc` therefore grows an optional `Target any`
field holding the underlying Go func value (one pointer slot; the
callee is already linked in since the adapter calls it). For a host
symbol, `Signature` synthesizes `Field` views from
`reflect.TypeOf(Target)` (param/result names are absent — positions
only) and `Pos` uses `runtime.FuncForPC(...).FileLine`.
`Doc` stays empty. `Target` is nil for intrinsics that don't declare
one; then `Signature`/`Pos` return nothing, same as a var/const.

## REPL: implicit access

- `:cd <ref>` — `REPL.Enter(ctx, ref)`: load the target and inject one
  pseudo `ImportRef{Alias:"."}` into the scratch package's import
  table on each `reload()`. Bare names resolve through the existing
  dot-import path. The pseudo ref carries a flag that bypasses the
  `token.IsExported` gate — `cd` means "enter the package", so
  unexported members are visible (the key difference from `import .`).
- `:cd` alone reports the current package; `:cd -` returns to `<repl>`.
- **cd changes name resolution only.** `x := ...` still hoists into the
  `<repl>` scratch package (option (a)); writing declarations *into*
  the visited package is a later, opt-in command (risky: `engine.pkgs`
  is shared, so mutating a Ready package affects every importer).
- `:ls [name]` — `Decls` of the current package, or `Fields`/`Methods`/
  `Signature` of a named symbol. CLI-side sugar over the same inspect
  intrinsics.

## Implementation notes

- `inspect/inspect.go` — stub declarations (host-package pattern);
  bound under the real module path.
- `inspect.go` (root) — the `Bind` table + view mapping. Needs engine
  internals (`loadPath`/`loadDir`, `materialize`, `fset` for
  positions, declaring-file import tables for `SymbolID`), so it
  installs in-process like `installStdlib`, not via `gen-intrinsics`.
- `VMCaller` grows `Package() *runtime.Package` (caller's package) to
  implement `Current` as an ordinary builtin.
- `runtime.BuiltinFunc` gains `Pkg *Package`, stamped by `Engine.Bind`
  after the package is constructed — bound intrinsics become
  `OwnerOf`-able (`inspect.PathOf(strings.Contains)` -> "strings").
  Predeclared builtins (`len`) keep nil → `OwnerOf` errors with a
  clear message.
- `runtime.ImportRef` gains an internal flag (e.g. `AllNames`) used by
  the REPL pseudo-import to skip the exported-name gate in
  `resolveGlobal`'s dot-import walk.
- `UsedSymbols` shares the same walk: per file, collect
  `SelectorExpr`s whose `X` resolves to an import-local name and map
  each through the import table to `SymbolID` — index-time work, no
  evaluation. Dot imports are invisible to this walk (same limitation
  as `vet`): an unqualified member reference can't be told from a
  local symbol.
- Predeclared idents (`int`, `string`, `error`, ...) map to
  `SymbolID{PackagePath: ":builtin:", Name}` — the pseudo path keeps
  `SameType`/`SymbolIDOf` total over builtin names.

## Open questions

- Package name (resolved): the original choice was `minigo.dev/inspect`
  vs folding into `host` vs `minigo.dev/pkg`; #1511 later removed the
  `minigo.dev` pseudo paths, so the final spelling is the real module
  path `github.com/podhmo/minigo/inspect`.
- `SameType` semantics: SymbolID-equality is strict (declared-type
  identity). A looser mode (underlying-shape equality, alias
  transparency) may be needed for real codegen — start strict.
- Interface decls: expose `MReqs`/`IEmbeds` as `Methods`-like views?
- Whether `:cd` ever gains a write mode (`:pin`/`:edit`) for
  session-scoped patching of a package's globals.

## Round-2 notes: interface members, `SourceOf`, and `:cd` write-mode

The three deferred items landed in one pass; what building each one
revealed, in the order it was worked. Tests came first per item
(`testdata/inspectuse` script calls for the inspect surface,
`TestREPLPinWrite` for write mode).

### Interface members

- **One uniform member view, plus two filtered ones.** `Fields` reads
  interface decls too — `InterfaceType.Methods` is an `*ast.FieldList`,
  so the struct `fieldList` path already produces the right shape:
  named method specs keep `Names` + a FuncType `TypeExpr`, unnamed
  elements come back `Embedded` with their type expression. The plan's
  open question resolved as *both*: `MReqs`/`IEmbeds` split the two
  element kinds (names mirror `TypeDef.MReqs`/`IEmbeds`), `Fields`
  stays the flat view.
- **A union constraint is one element, not many.** `~int | ~int64` is a
  single field whose Type is a BinaryExpr — its `Children` are the
  tilde terms. `IEmbeds` returns the BinaryExpr as one TypeExpr;
  callers walk `Children`.
- `SymbolID`/`Resolve` on an embedded element chase the name back to
  its decl unchanged — no extra work once elements flow through the
  Field path.

### `SourceOf` — the deferred `Bind` bypass

- The design text left a bound-shadowed package's real source out of
  scope; it turned out to matter quickly — `PackageOf("strings")`
  answers a bound object whose `Index` is nil, so nothing below the
  name list was inspectable.
- **`SourceOf` returns a detached package, not the canonical one.** It
  caches into a private `e.srcs` and is deliberately never published to
  `pkgs`/`byDir` — the bound shadow is intentional, so importers and
  `PackageOf` keep seeing the bound object while the source copy
  serves inspection only.
- Unbound paths return the canonical package (`SourceOf == PackageOf`
  there) so the locator stays total and callers need no bound-check
  branch.
- Caveat: value-layer access (`Value`/`TypeOf`) on real GOROOT source
  can trap on unimplemented constructs; the index/syntax layers are
  the intended use. Noted on the stub doc.

### `:cd` write-mode — `:pin`/`:unpin`

- **Why cell sharing, not store redirection.** `OpSetGlobal` writes
  `f.fn.Pkg.Globals` — the *executing function's own* package — so a
  repl-frame `x = v` can never reach `entered.Globals` directly.
  Patching therefore works by aliasing: `Pin` (after `EnsureReady` so
  decl globals exist) binds the entered package's var *cells* into the
  repl scope, and writes through a shared cell land in the package.
- **`x := v` reuses or shadows into a published cell.** Hoist first
  asks `entered.Globals` for an existing writable cell and re-aliases
  it; a non-cell member (bound `BuiltinFunc`, materialized func) or a
  new name gets a fresh cell published at commit — which is also how
  bound package members get patched. Plain `x = v` on a non-cell
  member stays a repl-local shadow (`Set` writes raw); documented
  divergence: patching those needs `:=`.
- **Consts stay read-only.** A const's cell carries `ReadOnly`, and the
  shared cell keeps it — `Label = "x"` traps like any const assign.
- **Func/type decls bind one object in both scopes.** `commitWrites`
  materializes the decl through the repl package and sets the same
  value into `p.Globals`, so `F` and `pkg.F` keep one identity.
  `pinnedDecls` records them because reload's materialization eviction
  would otherwise split bare `T` (fresh typedef) from `pkg.T` (the
  published one) — found while wiring `x.(T)` identity.
- **Methods graft onto the index, then evict the typedef.**
  `typeDefOf` freezes `td.Methods` at materialization, so a patched
  method decl is recorded into `Index.Types[recv].Methods` *and* the
  entered package's cached `Globals[recv]` typedef is dropped — next
  access rebuilds the method set. `index.ReceiverTypeName` was
  exported for the receiver peel.
- **Commit is per-input, after the step runs.** `pendingWrite`/
  `pendingDecls`/`pendingMethods` are recorded at accept time and
  published in `commitWrites` (after `sealConsts`, on every success
  path); `rollbackSource` clears them so a failed input never
  half-publishes.
- **Decouple on `:unpin`/`:cd -`/another `:cd`.** Written names stay
  in the package (they're shared cells). Borrowed names drop from the
  repl scope; names the alias shadowed are restored — `pinPre` keeps
  the repl binding object itself, so the pre-pin value (and cell
  identity for anything that referenced it) survives the pin.
- **The shared-package risk stands, contained.** Patches are
  session-wide — every importer through this engine sees them — but
  the REPL runs on a fresh session engine, so the blast radius is one
  repl session. `:ls` marks published decls `patch` and bare `:cd`
  shows `[pin]` so the mode is visible.
- Command naming took the plan's `:pin` suggestion with the explicit
  pair `:unpin` (over `:edit`, which implies a different session model).

### Post-review fixes (first Devin Review pass)

- **`pinPre` snapshots → saved bindings.** Unpin used to copy the
  shared cell's *current* value into a private cell for names that
  existed before Pin — so `x := 1` + pin + `x = 5` + unpin left repl
  `x` at 5 and lost the original 1. Now `pinPre` stores the displaced
  repl binding object and Unpin hands it back: the loan ends, you get
  your own variable — and writes stay where they went (the package).
- **Aliases are loans, not `pending` globals.** A `x := v` alias was
  also recorded in `pending`, so a *failed* input (e.g.
  `x := oops()`) deleted the repl binding mid-session and every later
  `x = v` fell back to a repl-local raw Set — silently unpatching.
  Aliased names now skip `pending` (the alias predates the input;
  rollback only removes what the input created).
- **Published decls move packages.** A published func/type kept
  `Pkg = <repl>`, so its body resolved globals through the repl
  package — under `:cd` that worked via the pseudo dot-import, but
  `:cd -` removed it and the patch broke for every caller. Commit now
  retargets `Function.Pkg`/`TypeDef.Pkg` (and nested method Pkgs) to
  the entered package — the patch *is* a package member, SymbolID
  included. Side effect: a patch can no longer see unpublished repl
  scratch decls — surfaced immediately rather than silently breaking
  on Leave, which is the honest behavior for a moved decl.
- **The decl's file context travels with it.** The second half of the
  same bug: `resolveGlobalE` reads `pkg.Scopes[file]`/`Imports[file]`,
  and a replFile has no entry inside the entered package — grafted
  methods (typed `Pkg` correctly by `typeDefOf`) couldn't resolve a
  single repl import. `graftScope` registers the repl file's import
  table into the entered package at commit, skipping the self
  dot-import.
- **Method grafts reach live typedefs too.** A method on a
  `:pin`-declared type (`type T2 ...` then `func (t T2) M()`) has no
  index entry in the entered package — the graft now falls back to
  the published `*runtime.TypeDef` in `Globals`, via a shared
  `engine.methodFunc` helper extracted from `typeDefOf`.

## Round-3 notes: coverage audit — how much "where defined" survives

A decl-kind × metadata matrix measured against the real API
(testdata/inspectuse pins every row). "source" rows are packages
reached via `PackageOf`/`DirOf`/`FileOf`/`SourceOf`/`Current` — they
carry an index; "bound" rows are intrinsic-bound packages where the
index is nil and only `Globals` exist.

### Source packages — full metadata on every decl kind

| decl kind | Package / File / Pos / Doc | type detail | pinned by |
| --- | --- | --- | --- |
| func | all | `Signature` — param names, types, per-param Pos | SymbolView, SignatureWalk, FieldPos |
| method | all | `Signature` + `Recv` | MethodsWalk, SignatureWalk, DeclMeta |
| struct | all | `Def` → StructType; `Fields` → Names/Tag/Embedded/Pos + `Type` | FieldsWalk, FieldPos, CompositeFields |
| newtype (`MyInt`) | all | `Def` → base expr; `UnWrap`/`Origin` → underlying | TypeExprNav, OriginNav, NamedFieldType |
| `*newtype` (`PInt`) | all | `Def` → StarExpr; `UnRef`/`Origin` | OriginNav, NamedFieldType |
| interface | all | `Fields`/`MReqs`/`IEmbeds`; `~T` unions as children | IfaceMembers |
| var / const | all | declared type unreachable — `Def` only accepts TypeSpec (limitation); value via `Value` | DeclMeta, VarValueRead |
| generic decl (`Pair[T]`, `Reduce[T Number]`) | all | `TypeParams` → name + constraint (a named constraint keeps a resolvable SymbolID) | TypeParamsList |

Field-level type chasing works for Ident (same-pkg decl or
predeclared), SelectorExpr (via the file's import table), and every
composite node `Children` understands (MapType/ChanType/FuncType/
StructType/InterfaceType/arrays/pointers/unions).

### Bound packages — host pseudo-decls; `SourceOf` restores full info

| thing | direct (bound shadow) | via `SourceOf` |
| --- | --- | --- |
| func (`strings.Contains`) | `Symbol` → host decl: Kind/Name/Package + `Signature` synthesized from `BuiltinFunc.Target` (types only — no names, no Pos) | full decl: File/Pos/Doc + named params (SourceOfSrc) |
| type (`strings.Builder`) | host decl: Kind/Name/Package only — `Fields`/`Methods` trap, `Def` leaks `*runtime.TypeDef` | full decl: Fields/Methods/Pos/Signature from GOROOT source (SourceOfStruct) |
| method value (`r.Size`) | host decl: Kind/Name + **Package (receiver's PkgPath), `Signature` (Recv + param/result types — no names), `Pos` (file:line from the declared method's Func PC)** — the bound value's own PC is a `reflect.methodValueCall` thunk | full decl via the type's source-side Methods |
| intrinsic without `Target` (`strings.Compare`) | host decl; `Signature` traps | full signature from source |

Bound File/Pos/Doc are therefore reachable wherever real source
exists — through `SourceOf`, never through the bound shadow.

### Verified limitations (each pinned by a trap test)

- `Def`/`Fields`/`Methods`/`MReqs` on a non-type or host decl traps
  (TypeOfFuncTrap, MReqsStructTrap, DefVarTrap, BoundFieldTrap,
  BoundMethodTrap — asserted Go-side via `e.Run` errors).
- `Resolve`/`Origin`/`UnWrap`/`SameType` stop at a bound package: the
  resolver consults the canonical package (no index), so `Resolve` on
  `strings.Builder` answers the same Kind:"host" pseudo-decl `Symbol`
  gives, and `UnWrap`/`Origin` leave the name as-is (ResolveBound,
  #921). Chasing into the definition needs a SourceOf-side lookup. A
  name the bound package does not have still traps — `no decl X in
  strings` (ResolveBoundMissTrap).
- `SymbolID` on an instantiated type (`Pair[int]` → IndexExpr)
  returns nil — the generic origin isn't reachable; `Children` yields
  only the type arguments (Instantiation).
- `Symbol` on an unknown name traps (MissingSymTrap).
- `Signature` on an intrinsic without `Target` traps (HostSigTrap).
- Host method builtins keep `Kind = "host"` and `Doc = ""`, and
  signature params are unnamed (reflect has no identifiers) — but
  owner, position, and types now resolve (HostMethodSym).
- `State` reflects how the package was reached: a `DirOf`-only load
  stops at `indexed`; a `SourceOf` package stays `indexed` (never
  initialized); the subject package flips to `ready` once `Value`
  triggers init (SourceOfStruct, VarValueRead — order-dependent in
  the test list).

### What's still not pinned

`Import.Pos`/`Import.Name` aliasing (only Path is asserted), `Doc` on
files (`File.Doc`), and error message text (only trap occurrence is
asserted, not the message).

### Post-audit fix: host method values

- **`BuiltinFunc.Method *reflect.Method`** — the ad-hoc builtin
  `memberOf` builds for `hostValue.name` now keeps the declared
  method. The method *value*'s PC is a `reflect.methodValueCall`
  trampoline (verified: resolves to `asm_amd64.s`), but
  `Method.Func.Pointer()` still points at the real code —
  `FuncForPC` gives `strings/reader.go:36` for `r.Size`.
- **Owner from the receiver**: `Method.Type.In(0)` is the receiver;
  peeling pointers yields `strings.Reader` → `PkgPath "strings"`, so
  `OwnerOf`/`PathOf`/`SymbolIDOf` recover the bound package instead
  of nil.
- **Signature keeps the receiver on `Sig.Recv`**: script method
  decls expose recv separately, and the host path mirrors that —
  `Params` are `In(1..)`, results are `Out(..)`, types only.

## Round-4 notes: host-side API surface for convert-define (issue #19)

#18's convert-define experiment identified four gaps between the script
intrinsics and their host-side counterparts. What landing each one
revealed — including the item that needed no code.

### `engine.SourceOf` — exported, not a `Package` flag

- The issue offered two shapes: export `SourceOf(path)`, or add a
  source flag to `engine.Package`. Chose the method: the bypass is an
  *operation* (build into the private `srcs` cache, never `pkgs`/`byDir`),
  not a mode of an existing load — a flag would suggest the two calls
  return the same object, which is exactly what they must not do.
- Landed as a rename of `sourceOf`; the script intrinsic is the only
  caller. Host code can now skip convert-define's `NewHostDecl`
  pseudo-decls for bound members and read the real decl (File/Pos/Doc,
  Fields/Methods) via `SourceOf` + `NewDecl`.

### `inspect.Sig` — accessors added, FFI shape kept

- `Sig.Params`/`Results` stay `*runtime.Slice`: scripts read them
  through reflective member dispatch, so re-typing to `[]*Field` would
  break the script API. The fix is additive — `ParamFields()` /
  `ResultFields()` unbox through `unboxFields`, mirroring what
  convert-define's hand-rolled `sigFields` did.
- Works for host signatures too: `hostDecl` boxes reflect-typed fields
  through the same `*runtime.GoValue` elements, so both `Sig` sources
  unbox identically.

### `TypeExpr.CanonicalName` — `TypeKey` semantics, generalized

- Port of convert-define's `model/typeref.go` `TypeKey`: SymbolID-backed
  `"import/path.Name"` for named types, plain names for builtins,
  `"*" + elem` for pointers, `""` for composites. Every consumer was
  going to re-implement it; now it lives next to `SymbolID`.
- **Unexpected wrinkle: host-backed exprs.** `TypeKey` only ever saw
  syntax exprs. `NewHostType` kinds are `"reflect:<kind>"`, so a
  `*strings.Builder` host expr is `"reflect:ptr"`, not `"StarExpr"`, and
  its `SymbolID` reports the builtin path with `t.String()` as the name.
  Coincidentally `"*strings.Builder"` — the right spelling through the
  wrong door — but `[]byte` would come back `"[]uint8"`: a
  non-SymbolID, non-canonical spelling a rule table could never match.
  Decided: peel `"reflect:ptr"` like `StarExpr` (via `Unref`) and
  report `""` for unnamed host composites, keeping the
  composite-means-empty contract identical across both backends.
- `TypeExpr.Sub` (the `withExpr` export, already written on #18's
  branch) landed here verbatim so the branch rebases without conflicts;
  combined with `CanonicalName` it names generic origins —
  `Pair[int].Sub(IndexExpr.X)` → `"<pkg>.Pair"`.

### Host-panic Go stack — already landed by #17

- **Unexpected event: a no-op item.** The issue listed "capture
  `debug.Stack()` at the `asScriptPanic` boundary" as open work, but
  #17 had already merged exactly that while the issue was being
  written — `asScriptPanic` fills `runtime.Panic.GoStack` on main, and
  the experiment-branch comment thread had noted it. Verified rather
  than re-implemented: pinned with a `"goroutine"` assertion on the
  `BoomViaBuiltin` traceback test so the coverage is explicit.

### Residual

- The issue's five boxes close once #18 rebases: it can drop
  `sigFields`, the `NewHostDecl` fallback in `lookupDecl`, and
  `model/typeref.go` `TypeKey` for the engine-side pieces here. Nothing
  else surfaced — decl-granular views remain sufficient for a real
  code generator.

## Round-5 notes: the inspect walk API for gen-sync — and its external review

This round grew the script-facing inspect surface until gen-sync's
collection rules could be written entirely in interpreted code, then
went through an external review in two passes — confirmed bugs fixed
on the branch itself (`devin/1791052394-inspect-implementers`, #197),
refactor candidates judged item by item and landed as stacked PRs
(#253–#260, stack #261). This note covers the inspect side; the
gen-sync half is in `plan-gen-sync.md` round-2.

### What the feature pass implemented

- **Structured positions** — decl/import/field `Pos` and
  `inspect.Pos(d)` return `*Position{File, Line, Column}` (nil for
  host symbols); `Pos.String()` keeps the old spelling, so scripts
  compare fields instead of splitting `"file:line:col"` text.
- **A script-answerable `SymbolID`** — `inspect.SymbolID` now returns
  `*runtime.SymbolID`: nil for expressions that name nothing, where
  the old `runtime.NIL` facade could not be compared against `nil` in
  valid Go. `scanx.TypeRefName` keys on the id's fields instead of
  re-parsing `CanonicalName` text.
- **Value-spec type surfaces** — `inspect.DeclType(d)` reads the type
  declared on a var/const spec (an empty const spec inherits the
  nearest non-empty spec's type via `InheritedType`); `inspect.IsAlias`
  reads `TypeSpec.Assign` to partition every type decl into
  alias|defined — orthogonal to enum-ness and to `Def`'s shape.
- **`EnumMembers`** — the package's const decls explicitly typed with
  the decl, in source order. Linking compares `SymbolID`, so untyped
  and selector-typed (`time.Duration`) consts never match.
- **`TypeFields`** — a composite type expression's member elements:
  a struct spelling's fields (names, type, tag) or an interface
  spelling's elements (named specs vs Embedded). The TypeExpr-level
  counterpart of `Fields`; reflect-backed expressions answer too, so
  anonymous composites are readable where no decl names them.
- **Instantiation bases in `Children`** — `IndexExpr`/`IndexListExpr`
  lead their children with the base (`List[Inner]` → `List`, `Inner`),
  so recursive walks reach generic containers through instantiations;
  `SameType` gained the base as a comparison child. Found mid-round:
  `Pair[int]` had compared equal to `Cage[int]` because indices were
  the only children.
- **`MethodSet`** — a type's declared methods plus members promoted
  through embedded fields, walked transitively, as
  `Method{Name, Sig, Decl, Via}` (Decl nil for interface specs, Via
  names the promoting decl). The contract is "usable through `*T`" —
  see decisions below.
- **`Implementers`** — the index-level "every type implementing I" for
  one package: each decl's method set checked against the interface's
  specs, signatures compared position-wise via `SameType` (params,
  results, variadicity). Interfaces satisfy interfaces — iface itself
  is returned; concrete-only callers filter by `Def(d).Kind`.
- **Non-trapping `MReqs`/`IEmbeds`** — non-interface type decls report
  nil (non-type decls still trap as category errors), so scripts
  iterate directly instead of pre-gating every call on
  `Def(d).Kind == "InterfaceType"`.
- **Deterministic output** — `Methods`/`MethodSet` sort by name;
  `index.TypeDeclInfo.Methods` is a map and its order is not stable.

Everything above is inspect-layer only — the interpreter proper
needed none of it (the one exception, `Children` bases, also repaired
`SameType` for convert-define's `registerImports`).

### What the external review found — the bug pass

- **`ImplementersOf` ignored embedded-interface requirements** — the
  false-positive source of the round. `requiredSpecs` now collects the
  spec set transitively through embedded interface decls, and
  constraint elements (`~T`, unions, embedded non-interfaces) report a
  loud error instead of a silently empty requirement.
- **`chaseType` borrowed `kids[0]` of any composite** — `[]T`, `map[K]T`,
  `func(T)` aliases stole the element's method set. The descent is now
  restricted to `StarExpr`/`ParenExpr`/`IndexExpr`/`IndexListExpr` —
  the spellings that actually denote the named decl.
- **`ptrEmbed` did not propagate** — `S{*A}` with `A{B}` lost `B`'s
  pointer-receiver members. The BFS queue carries `cur.ptr || byPtr`.
- **Shadowing ignored promotion depth** — DFS field order let a deeper
  member claim a name first. Promotion is now breadth-first; the
  shallower spelling shadows.
- **Contract documented, not changed** — the set answers "usable
  through `*T`": declared methods count with either receiver while
  promotion follows the value rules. Now stated on `MethodSetOf`,
  `ImplementersOf`, and the stubs.

### What the refactor pass landed

- **Shared embedded-interface flattener** (#254): `requiredSpecs` and
  `promoteIfaceSpecs` each walked embedded elements with subtly
  different rules — the asymmetry that produced the first bug. Both now
  call `walkIfaceSpecs`, a yield-driven walker; the caller decides
  whether a constraint element is fatal (required side) or irrelevant
  (promotion side).
- **Embedded `error` is a real spec** (#254): it used to be skipped
  like `any`; the walker yields a synthesized `Error() string` —
  `interface{ error; Talk() }` now rejects Talk-only types and
  `MethodSet` reports the promoted `Error`.
- **Alias embeds promote through** (#254): the promotion side resolved
  embeds by `res(sid)` alone, so `interface{ AliasOfIface }` promoted
  nothing; `chaseType` handles the alias layer on both sides.
- **Same-depth ambiguity excludes** (#256): the earlier "first in
  declaration order wins" approximation is replaced by Go's rule —
  `winners` records (depth, declaring-decl key) per name, a second
  *distinct* decl at the winning depth marks the selector ambiguous
  and drops the member, while two paths to the same decl (a diamond)
  count once.
- **Aliases collapse in signature matching** (#258): `specSame`
  mirrors `SameType` and unwraps alias layers at every node via
  `collapseAlias` — `M() Str` with `Str = string` satisfies
  `M() string`. Public `SameType` keeps declared identity — the two
  APIs answer different questions (declaration identity vs Go's
  identical-types).
- **`BuiltinPackagePath` script-visible** (#259): bound as a plain
  string on the `inspect` package (the `runtime.GOOS` precedent), so
  interpreted code compares `sid.PackagePath` against the real
  sentinel instead of a `"/"` shape heuristic.
- **One flattener for field lists** (#260): `paramTypes` builds the
  `Field` view and delegates to `expandFieldTypes`.

### Unplanned events

- **The review itself** — five semantic bugs confirmed by live repro
  through the engine (the first four bullets of the bug pass), each
  pinned by a testdata fixture before the fix landed. The review also
  established that the feature pass's "usable through `*T`" method-set
  hybrid was intentional, not a bug — so the fix was documentation.
- **Bound packages were invisible mid-round** — `Explorer.Lookup`
  resolved decls through `inspect.PackageOf`, so a path the engine
  `Bind()`s answered with host pseudo-decls carrying no index and the
  subtree walk silently stopped. `inspect.SourceOf` was added to keep
  the source index behind the bound shadow (`5af1652`).
- **The `SymbolID`/`Pos` shapes had to change under the script** —
  `runtime.NIL` couldn't be nil-compared in valid Go, and string
  positions made scripts split text; both returns became structured
  pointers mid-round.
- **`inspect` constants are unreachable from interpreted code** — the
  bind map carried only `BuiltinFunc`s, so the bug pass could not use
  `BuiltinPackagePath` in `scanx` and documented a `"/"` heuristic
  instead. The refactor pass resolved it by binding raw values — no
  new mechanism was needed, the map accepted them all along.
- **Package metadata is gated script-side** — `sp.Name` traps; the
  package-name fix uses `inspect.Name(inspect.SourceOf(path))`, which
  is why it took an API-level accessor and not a field read.

### Decisions and kept approximations

- **The method set answers "usable through `*T`"** — neither Go's `T`
  nor `*T` set: declared methods count with either receiver, while
  promotion follows the value rules. Chosen because the callers ask
  "can this type be *used as* I" (a `*T` is always obtainable); a
  strict value-set mode was considered and deferred — callers wanting
  assignability filter receivers themselves.
- **`SameType` is declared identity, strict** — an alias is its own
  `SymbolID` and does not fold to its target. Signature/spec matching
  got its own collapsing comparator (`specSame`, #258) rather than
  weakening the declaration-level API.
- **Interfaces satisfy interfaces** — `Implementers` returns iface
  itself plus every interface covering its specs; the concrete-type
  question is the caller's filter, not the lookup's policy.
- **An alias borrows its target's whole set** — `GB = GreetBase`
  carries GreetBase's methods identically, pointer receivers included;
  defined types still do not inherit.
- **Unresolvable foreign-package embeds contribute nothing**, and
  constraint errors report after a complete walk, not at the first
  element — the lookup degrades quietly where the index can't see,
  loudly where the question is malformed.
- **Host-bound embeds are read from the binding, never as empty** —
  since #932 an embed like `fmt.Stringer` resolves to a Kind "host"
  decl with no AST, which the walker used to skip, so
  `interface{ fmt.Stringer }` listed every type. The host decl now
  keeps its `runtime.TypeDef`: a binding that carries its requirement
  AST (`fmt.Stringer`, `fmt.GoStringer`) is walked like a source
  interface on both the requirement and the candidate side (a struct
  embedding `fmt.Stringer` promotes `String`), and a bound interface
  can be passed to `Implementers` directly. A binding that only names
  its methods (`io.Reader`'s `MReqs`) is an unknown requirement and
  traps; a bound non-interface embed is a constraint term.
- Refactor verdicts — 要: the shared walker, error spec, ambiguity
  exclusion, alias collapse in matching, the bound constant, the
  flattener merge, the gen-sync package-name fix. 不要: anything
  already resolved in the bug pass (sorts, dead `ed != s`, `ft`
  assert guard, anonymous literals — verified and skipped).

### Residual

- `scanx.HasMethod` still compares `Type.Text` — the script layer
  holds no `Resolver`, so alias collapsing stays unreachable there.
- Requirement-side same-name specs (an interface spelling `M` twice
  with different signatures — invalid Go anyway) just cannot be
  satisfied: `covers` requires every spec independently.
- ~~The interpreter's own `findMethod` remains DFS first-wins~~ — the
  interpreter now resolves every promoted member through
  `promotedMember`'s breadth-first walk (the same walk fields use);
  `findMethod` and the `FindMethod` hook are gone.
- Per-package scope stands — `Implementers` answers for one package's
  index; walking the import closure for the full picture is the
  caller's job (gen-sync does it with `collect`).
