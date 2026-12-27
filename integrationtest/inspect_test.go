package integrationtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/podhmo/minigo"
)

// TestInspect exercises the inspect intrinsics through a real script
// (testdata/inspectuse) against a source package
// (testdata/inspectpkg) and the bound stdlib.
func TestInspect(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	for _, fn := range []string{
		"PkgAccess",
		"DeclsList",
		"SymbolView",
		"DocTrim",
		"FieldsWalk",
		"MethodsWalk",
		"MethodsPkg",
		"MethodsFile",
		"MethodsDup",
		"SignatureWalk",
		"SigArity",
		"TypeExprNav",
		"OriginNav",
		"OwnerChain",
		"HostSignature",
		"CurrentPkg",
		"ImportsList",
		"CommentsWalk",
		"ValueLayer",
		"BoundDecls",
		"RecursiveOrigin",
		"ShapeDetails",
		"MethodValueSym",
		"HostPtrOwner",
		"TypeOfType",
		"IfaceMembers",
		"MReqsStructEmpty",
		"SourceOfSrc",
		// coverage-gap pass — see the round-3 audit in
		// docs/sketch/plan-package-introspection.md
		"DeclMeta",
		"FieldPos",
		"PkgMeta", // asserts State=="indexed" — keep before VarValueRead
		"CompositeFields",
		"NamedFieldType",
		"Instantiation",
		"AnonFieldWalk",
		"PromotedWalk",
		"ImplementersWalk",
		"TypeParamsList",
		"TypeParamMark",
		"ViewTypeAsserts",
		"RuntimePackageIdentity",
		"RuntimePackageTag",
		"TypeOfNamed",
		"BoundTypeSym",
		"ResolveBound", // a bound member resolves to its host pseudo-decl (#921)
		"LookupResolveMiss",
		"HostMethodSym",
		"SourceOfStruct",
		"EnumWalk",
		"EnumScalars",
		"AliasWalk",
		"VarValueRead", // flips the package State to "ready"
		"InitializerView",
		"PkgMetaView", // metadata via accessors; member shadow wins (#26)
		"BuiltinPathConst",
		"ASTWalk",
		"ASTTypedNil",         // nil host pointer fields are typed nils
		"ASTInspect",          // go/ast walkers over host nodes (#939)
		"ASTResolveRecipe",    // go/ast dispatch + name resolution with today's API (#940)
		"ASTHostTwin",         // host slices outside go/ast: generics, slice asserts
		"ASTSourceIfaces",     // host nodes satisfy go/ast interfaces with unexported methods
		"ASTHostTokens",       // token.Token fields equal go/token constants (#944)
		"ASTHostTokensNested", // ... nested in structs/arrays/keys and through generics
		"ASTHostTokensTyped",  // ... but never a same-payload value of another type
		"ASTHostTokensOrder",  // ... and order among the constants in slices helpers
		"BodyWalk",
		"BodyNil",
		"BodyScope",
		"BodyLocalDecls",
		"BodyBuiltins",
		"BodyImportName",
		"BodyPkgClauseImport",
		"BodyNonRefIdents",
		// lenient locators: FileOf/PackageOf build like DirOf — a target
		// that cannot compile still enumerates its decls.
		"FileOfDup",
		"PackageOfDup",
		"LookupSymbolMiss",
		// soft loaders: nil on "names nothing", error on "found but broken"
		"LookupDirOfMiss",
		"LookupPackageOfMiss",
		"LookupSourceOfMiss",
		"LookupFileOfMiss",
		"BoundOfHit",
		"BoundOfMiss",
	} {
		if got := run(t, e, "../testdata/inspectuse", fn); got != "ok" {
			t.Errorf("%s: %v", fn, got)
		}
	}

	// TypeOf on a non-type decl must trap, not return a func value
	if _, err := e.Run(context.Background(), "../testdata/inspectuse", "TypeOfFuncTrap"); err == nil {
		t.Error("TypeOfFuncTrap: expected trap for func decl, got nil")
	}
	// remaining documented limitations must also trap, not misreport
	for _, fn := range []string{
		"DefVarTrap",       // Def is TypeSpec-only — var/const types unreachable
		"DeclTypeFuncTrap", // DeclType is ValueSpec-only — funcs/types trap
		"DeclTypeTypeTrap",
		"EnumMembersFuncTrap",  // EnumMembers is a type view — funcs trap
		"EnumMembersBoundTrap", // bound types carry no index to walk
		"ImplementersStructTrap",
		"ImplementersConstraintTrap", // constraint interfaces have no implementers
		"IsAliasFuncTrap",            // IsAlias is a type view — funcs trap
		"IsAliasBoundTrap",           // bound types carry no declaration
		"InitializerFuncTrap",        // Initializer is a value-spec view
		"InitializerTypeTrap",        // a type decl has no initializer
		"TypeFieldsIdentTrap",        // a named leaf is not a composite
		"MethodSetFuncTrap",          // the method set is a type view
		"ResolveBoundMissTrap",       // a bound pkg lacks the name -> no decl
		"MissingSymTrap",             // unknown symbol name
		"LookupSymbolArgTrap",        // LookupSymbol keeps the arg contract
		"LookupDirOfEmptyTrap",       // dir exists but holds no Go files -> error
		"LookupPackageOfEmptyTrap",   // path resolves to an unbuildable dir -> error
		"LookupSourceOfEmptyTrap",    // source resolves to an unbuildable dir -> error
		"LookupFileOfBrokenTrap",     // existing path that is no Go file -> error
		"BoundFieldTrap",             // bound type has no decl for Fields
		"BoundMethodTrap",            // bound type has no index for Methods
		"HostSigTrap",                // intrinsic without Target has no signature
		"ImportRefTrap",              // import refs stay namespace-strict
		"PkgUnknownTrap",             // neither member nor field -> undefined
		"PkgUnexportedTrap",          // unexported names trap
		"PkgDirTrap",                 // metadata field names trap with an inspect.* hint
		"CurPkgPathTrap",             // the reported d.Package.Path shape stays loud
		"ASTBoundTrap",               // bound symbols carry no AST node
		"BodyTypeTrap",               // a type decl has no body
		"BodyBoundTrap",              // bound symbols carry no body
		"PackagesMissTrap",           // a missing root is an error — no Lookup twin
	} {
		if _, err := e.Run(context.Background(), "../testdata/inspectuse", fn); err == nil {
			t.Errorf("%s: expected trap, got nil", fn)
		}
	}
	// metadata misses spell the inspect.* accessor in the trap message
	for fn, want := range map[string]string{
		"PkgDirTrap":     "inspect.Dir(pkg)",
		"CurPkgPathTrap": "inspect.Path(pkg)",
	} {
		_, err := e.Run(context.Background(), "../testdata/inspectuse", fn)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected trap mentioning %q, got %v", fn, want, err)
		}
	}
	// a lazy import that fails to load must surface the load error —
	// never the "expects a type decl" argument-shape error
	if _, err := e.Run(context.Background(), "../testdata/badimport", "LoadErr"); err == nil {
		t.Error("LoadErr: expected the import's load error")
	} else if strings.Contains(err.Error(), "expects") {
		t.Errorf("LoadErr: load error masked as argument error: %v", err)
	}
}

// TestInspectPackages exercises inspect.Packages over a tempdir repo
// whose nested module must claim its own subtree — the enumeration
// shape the test-detect plan asks for.
func TestInspectPackages(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":             "module example.com/root\n\ngo 1.24\n",
		"root.go":            "package root\n\nfunc Root() {}\n",
		"root_test.go":       "package root\n",
		"sub/sub.go":         "package sub\n\nfunc Sub() {}\n",
		"onlytest/x_test.go": "package onlytest\n\nimport \"strings\"\n\nvar _ = strings.NewReader\n",
		"nested/go.mod":      "module example.com/nested\n\ngo 1.24\n",
		"nested/n.go":        "package nested\n\nfunc N() {}\n",
	}
	writeModule(t, dir, files)
	e := newEngine(t)
	if got := run(t, e, "../testdata/inspectuse", "PackagesWalk", dir); got != "ok" {
		t.Errorf("PackagesWalk: %v", got)
	}
}

// TestInspectSearch runs a module-wide search from a script, and checks
// that confinement to a directory covers what the search reads.
func TestInspectSearch(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":          "module example.com/root\n\ngo 1.24\n",
		"sub/sub.go":      "package sub\n\ntype T struct{}\n\nfunc (*T) Close() error { return nil }\n",
		"sub/sub_test.go": "package sub\n\nfunc use(t *T) { t.Close() }\n",
		"app/app.go":      "package app\n\nimport \"io\"\n\nfunc use(c io.Closer) { c.Close() }\n",
		"nested/go.mod":   "module example.com/nested\n\ngo 1.24\n",
		"nested/n.go":     "package nested\n",
	}
	writeModule(t, dir, files)
	e := newEngine(t)
	want := "3 example.com/root/sub.use func use(t *T) { t.Close() }  true;" +
		"|5 example.com/root/app.use func use(c io.Closer) { c.Close() } io.Closer false;" +
		"|example.com/root/sub.T true|1"
	if got := run(t, e, "../testdata/inspectuse", "SearchModule", dir); got != want {
		t.Errorf("SearchModule:\n got %v\nwant %s", got, want)
	}
	if got := run(t, e, "../testdata/inspectuse", "SearchMissing", dir); !strings.Contains(got.(string), "Nope") {
		t.Errorf("SearchMissing: %v", got)
	}

	const outside = "outside the allowed roots"
	script := "package main\n\nimport \"github.com/podhmo/minigo/inspect\"\n\n" +
		"func Search() { if _, err := inspect.SearchIn(\".\").Impl(\"io.Closer\"); err != nil { panic(err) } }\n\n" +
		"func Packages() { inspect.Packages(\".\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "app", "app.go"), []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	confined := func(when, dir string) {
		t.Helper()
		e := minigo.NewEngine(dir, testAssets, minigo.WithAllowedRoots(dir))
		for _, fn := range []string{"Search", "Packages"} {
			if _, err := e.Run(context.Background(), dir, fn); err == nil || !strings.Contains(err.Error(), outside) {
				t.Errorf("%s: %s: err = %v, want one that says %q", when, fn, err, outside)
			}
		}
	}
	app := filepath.Join(dir, "app")
	confined("go.mod above the root", app)

	writeModule(t, app, map[string]string{"go.mod": "module example.com/app\n\ngo 1.24\n", "nested/n.go": "package nested\n"})
	if err := os.Symlink(filepath.Join(dir, "nested", "go.mod"), filepath.Join(app, "nested", "go.mod")); err != nil {
		t.Skip(err)
	}
	confined("nested go.mod linked from outside", app)
}

// A resolved-but-broken module graph is "found but broken", not a miss:
// cyclic replaces surface the config error instead of LookupPackageOf
// answering nil.
func TestLookupPackageOfBrokenGraph(t *testing.T) {
	dir := t.TempDir()
	gomod := `module cycmod

go 1.24

require example.com/a v0.0.0
require example.com/b v0.0.0

replace example.com/a => example.com/b v0.0.0
replace example.com/b => example.com/a v0.0.0
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}
	script := `package main

import "github.com/podhmo/minigo/inspect"

func LookupCyclic() string {
	inspect.LookupPackageOf("example.com/a")
	return "ok"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(dir, testAssets)
	_, err := e.Run(context.Background(), dir, "LookupCyclic")
	if err == nil {
		t.Fatal("LookupCyclic: want the broken-graph error, got nil")
	}
	if !strings.Contains(err.Error(), "cycle") {
		t.Errorf("LookupCyclic: want the replace-cycle error, got %v", err)
	}
}
