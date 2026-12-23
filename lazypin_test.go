package minigo

import (
	"context"
	"strings"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

const (
	lazyMainPath      = "github.com/podhmo/minigo/testdata/lazypin/main"
	lazyDepAPath      = "github.com/podhmo/minigo/testdata/lazypin/depa"
	lazyDepBPath      = "github.com/podhmo/minigo/testdata/lazypin/depb"
	lazyDepCPath      = "github.com/podhmo/minigo/testdata/lazypin/depc"
	lazyChainMidPath  = "github.com/podhmo/minigo/testdata/lazypin/chainmid"
	lazyChainLeafPath = "github.com/podhmo/minigo/testdata/lazypin/chainleaf"
	lazyOddNamePath   = "github.com/podhmo/minigo/testdata/lazypin/oddname"
)

func builtPackage(e *Engine, path string) (*runtime.Package, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.pkgs[path]
	return p, ok
}

func requireBuiltPackage(t *testing.T, e *Engine, path string) *runtime.Package {
	t.Helper()
	p, ok := builtPackage(e, path)
	if !ok {
		t.Fatalf("package %s was not built", path)
	}
	return p
}

func requirePackageState(t *testing.T, e *Engine, path string, want runtime.State) {
	t.Helper()
	p := requireBuiltPackage(t, e, path)
	if got := p.State(); got != want {
		t.Errorf("package %s state = %v, want %v", path, got, want)
	}
}

func requirePackageAbsent(t *testing.T, e *Engine, path string) {
	t.Helper()
	if p, ok := builtPackage(e, path); ok {
		t.Errorf("package %s was built to state %v; execution never reached it", path, p.State())
	}
}

// importMaterialized reports whether any ref for path in pkg has been
// materialized to Indexed. It never triggers the ref itself.
func importMaterialized(t *testing.T, pkg *runtime.Package, path string) bool {
	t.Helper()
	found := false
	materialized := false
	for _, refs := range pkg.Imports {
		for _, ref := range refs {
			if ref.Path != path {
				continue
			}
			found = true
			if _, done := runtime.PeekImport(ref); done {
				materialized = true
			}
		}
	}
	if !found {
		t.Fatalf("package %s has no import ref for %s", pkg.Path, path)
	}
	return materialized
}

func requireImportMaterialization(t *testing.T, pkg *runtime.Package, path string, want bool) {
	t.Helper()
	if got := importMaterialized(t, pkg, path); got != want {
		t.Errorf("import %s materialized = %v, want %v", path, got, want)
	}
}

func requireImportNameNotProbed(t *testing.T, pkg *runtime.Package, path string) {
	t.Helper()
	found := false
	for _, refs := range pkg.Imports {
		for _, ref := range refs {
			if ref.Path != path {
				continue
			}
			found = true
			if name, done := runtime.PeekImportPackageName(ref); done {
				t.Errorf("import %s package name was probed as %q; execution never qualified through a real-name import", path, name)
			}
		}
	}
	if !found {
		t.Fatalf("package %s has no import ref for %s", pkg.Path, path)
	}
}

// requireSymbolCompile checks the lazy compilation state of a package-level
// function. Calling Member here is safe only for packages the scenario has
// already initialized; the member query itself materializes but never compiles.
func requireSymbolCompile(t *testing.T, e *Engine, pkgPath, name string, wantCompiled bool) {
	t.Helper()
	pkg := requireBuiltPackage(t, e, pkgPath)
	v, err := runtime.Member(pkg, name, e.materialize)
	if err != nil {
		t.Fatalf("Member(%s.%s): %v", pkgPath, name, err)
	}
	fn, ok := v.(*runtime.Function)
	if !ok {
		t.Fatalf("Member(%s.%s) = %T, want *runtime.Function", pkgPath, name, v)
	}
	if got := fn.Chunk != nil; got != wantCompiled {
		t.Errorf("function %s.%s compiled = %v, want %v", pkgPath, name, got, wantCompiled)
	}
}

func requireTypeMethodCompile(t *testing.T, e *Engine, pkgPath, typeName, methodName string, wantCompiled bool) {
	t.Helper()
	pkg := requireBuiltPackage(t, e, pkgPath)
	v, err := runtime.Member(pkg, typeName, e.materialize)
	if err != nil {
		t.Fatalf("Member(%s.%s): %v", pkgPath, typeName, err)
	}
	td, ok := v.(*runtime.TypeDef)
	if !ok {
		t.Fatalf("Member(%s.%s) = %T, want *runtime.TypeDef", pkgPath, typeName, v)
	}
	fn := td.Methods[methodName]
	if fn == nil {
		t.Fatalf("type %s.%s has no method %s", pkgPath, typeName, methodName)
	}
	if got := fn.Chunk != nil; got != wantCompiled {
		t.Errorf("method %s.%s.%s compiled = %v, want %v", pkgPath, typeName, methodName, got, wantCompiled)
	}
}

// requireMemberNotCached detects a value member touched at run time. A
// function cached here was at least selected; compile state is checked
// separately where the package can be queried safely.
func requireMemberNotCached(t *testing.T, e *Engine, pkgPath, name string) {
	t.Helper()
	pkg := requireBuiltPackage(t, e, pkgPath)
	if v, ok := pkg.Globals.Get(name); ok {
		t.Errorf("member %s.%s was materialized at run time (%T); execution never reached it", pkgPath, name, v)
	}
}

type lazySymbol struct {
	pkg  string
	name string
}

type lazyScenario struct {
	name string
	fn   string
	args []runtime.Value

	wantStates  map[string]runtime.State
	wantAbsent  []string
	mainImports map[string]bool
	chainImport *bool

	compiled   []lazySymbol
	uncompiled []lazySymbol
	uncached   []lazySymbol

	checkTypeMethod bool
	allowNameProbes bool
}

func runLazyScenario(t *testing.T, opts []Option, sc lazyScenario) {
	t.Helper()
	ctx := context.Background()
	e := NewEngine(".", opts...)
	if _, err := e.Run(ctx, "./testdata/lazypin/main", sc.fn, sc.args...); err != nil {
		t.Fatalf("Run(%s): %v", sc.fn, err)
	}

	for path, state := range sc.wantStates {
		requirePackageState(t, e, path, state)
	}
	for _, path := range sc.wantAbsent {
		requirePackageAbsent(t, e, path)
	}
	mainPkg := requireBuiltPackage(t, e, lazyMainPath)
	for path, want := range sc.mainImports {
		requireImportMaterialization(t, mainPkg, path, want)
		if !sc.allowNameProbes {
			requireImportNameNotProbed(t, mainPkg, path)
		}
	}
	if sc.chainImport != nil {
		mid := requireBuiltPackage(t, e, lazyChainMidPath)
		requireImportMaterialization(t, mid, lazyChainLeafPath, *sc.chainImport)
		requireImportNameNotProbed(t, mid, lazyChainLeafPath)
	}
	for _, sym := range sc.compiled {
		requireSymbolCompile(t, e, sym.pkg, sym.name, true)
	}
	for _, sym := range sc.uncompiled {
		requireSymbolCompile(t, e, sym.pkg, sym.name, false)
	}
	for _, sym := range sc.uncached {
		requireMemberNotCached(t, e, sym.pkg, sym.name)
	}
	if sc.checkTypeMethod {
		requireTypeMethodCompile(t, e, lazyDepBPath, "T", "M", false)
	}
}

func boolp(v bool) *bool { return &v }

// TestLazyLoadingSuite is the cross-package inventory of lazy loading:
// which packages are located/indexed, which initializers execute, and
// which function symbols compile. The fixture deliberately keeps used
// and unused references in the same importing file, so file-level import
// granularity cannot hide an eager scan.
func TestLazyLoadingSuite(t *testing.T) {
	scenarios := []lazyScenario{
		{
			name: "use-only-direct-dependency",
			fn:   "UseOnlyA",
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepAPath: runtime.Ready,
			},
			wantAbsent: []string{lazyDepBPath, lazyDepCPath, lazyChainMidPath, lazyChainLeafPath, lazyOddNamePath},
			mainImports: map[string]bool{
				lazyDepAPath:     true,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: false,
				lazyOddNamePath:  false,
			},
			compiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyDepAPath, "Next"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "TypeQueryOnly"},
				{lazyMainPath, "BranchNotTaken"},
				{lazyMainPath, "UseChainMid"},
				{lazyDepAPath, "Uncalled"},
			},
		},
		{
			name: "untaken-direct-branch",
			fn:   "BranchNotTaken",
			args: []runtime.Value{false},
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepAPath: runtime.Ready,
			},
			wantAbsent: []string{lazyDepBPath, lazyDepCPath, lazyChainMidPath, lazyChainLeafPath, lazyOddNamePath},
			mainImports: map[string]bool{
				lazyDepAPath:     true,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: false,
				lazyOddNamePath:  false,
			},
			compiled: []lazySymbol{
				{lazyMainPath, "BranchNotTaken"},
				{lazyDepAPath, "Next"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyMainPath, "TypeQueryOnly"},
				{lazyDepAPath, "Uncalled"},
			},
		},
		{
			name: "direct-type-query",
			fn:   "TypeQueryOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepBPath: runtime.Indexed,
			},
			wantAbsent: []string{lazyDepAPath, lazyDepCPath, lazyChainMidPath, lazyChainLeafPath, lazyOddNamePath},
			mainImports: map[string]bool{
				lazyDepAPath:     false,
				lazyDepBPath:     true,
				lazyDepCPath:     false,
				lazyChainMidPath: false,
				lazyOddNamePath:  false,
			},
			compiled: []lazySymbol{
				{lazyMainPath, "TypeQueryOnly"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyMainPath, "BranchNotTaken"},
			},
			uncached: []lazySymbol{
				{lazyDepBPath, "Get"},
			},
			checkTypeMethod: true,
		},
		{
			name: "real-name-type-query",
			fn:   "OddTypeOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath:    runtime.Ready,
				lazyOddNamePath: runtime.Indexed,
			},
			wantAbsent: []string{lazyDepAPath, lazyDepBPath, lazyDepCPath, lazyChainMidPath, lazyChainLeafPath},
			mainImports: map[string]bool{
				lazyDepAPath:     false,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: false,
				lazyOddNamePath:  true,
			},
			compiled: []lazySymbol{
				{lazyMainPath, "OddTypeOnly"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyMainPath, "TypeQueryOnly"},
			},
			uncached: []lazySymbol{
				{lazyOddNamePath, "Get"},
			},
			allowNameProbes: true,
		},
		{
			name: "transitive-simple-call",
			fn:   "UseChainMid",
			wantStates: map[string]runtime.State{
				lazyMainPath:     runtime.Ready,
				lazyChainMidPath: runtime.Ready,
			},
			wantAbsent: []string{lazyDepAPath, lazyDepBPath, lazyDepCPath, lazyChainLeafPath, lazyOddNamePath},
			mainImports: map[string]bool{
				lazyDepAPath:     false,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: true,
				lazyOddNamePath:  false,
			},
			chainImport: boolp(false),
			compiled: []lazySymbol{
				{lazyMainPath, "UseChainMid"},
				{lazyChainMidPath, "Simple"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyChainMidPath, "Branch"},
				{lazyChainMidPath, "TypeOnly"},
			},
		},
		{
			name: "untaken-transitive-branch",
			fn:   "ChainBranchNotTaken",
			wantStates: map[string]runtime.State{
				lazyMainPath:     runtime.Ready,
				lazyChainMidPath: runtime.Ready,
			},
			wantAbsent: []string{lazyDepAPath, lazyDepBPath, lazyDepCPath, lazyChainLeafPath, lazyOddNamePath},
			mainImports: map[string]bool{
				lazyDepAPath:     false,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: true,
				lazyOddNamePath:  false,
			},
			chainImport: boolp(false),
			compiled: []lazySymbol{
				{lazyMainPath, "ChainBranchNotTaken"},
				{lazyChainMidPath, "Branch"},
			},
			uncompiled: []lazySymbol{
				{lazyChainMidPath, "Simple"},
				{lazyChainMidPath, "TypeOnly"},
			},
		},
		{
			name: "transitive-type-query",
			fn:   "ChainTypeOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath:      runtime.Ready,
				lazyChainMidPath:  runtime.Ready,
				lazyChainLeafPath: runtime.Indexed,
			},
			wantAbsent: []string{lazyDepAPath, lazyDepBPath, lazyDepCPath},
			mainImports: map[string]bool{
				lazyDepAPath:     false,
				lazyDepBPath:     false,
				lazyDepCPath:     false,
				lazyChainMidPath: true,
				lazyOddNamePath:  false,
			},
			chainImport: boolp(true),
			compiled: []lazySymbol{
				{lazyMainPath, "ChainTypeOnly"},
				{lazyChainMidPath, "TypeOnly"},
			},
			uncompiled: []lazySymbol{
				{lazyChainMidPath, "Simple"},
				{lazyChainMidPath, "Branch"},
			},
			uncached: []lazySymbol{
				{lazyChainLeafPath, "Get"},
			},
		},
	}

	for _, mode := range []struct {
		name string
		opts []Option
	}{
		{"normal", nil},
		{"strict", []Option{WithStrictLazyCompile()}},
	} {
		for _, sc := range scenarios {
			t.Run(mode.name+"/"+sc.name, func(t *testing.T) {
				runLazyScenario(t, mode.opts, sc)
			})
		}
	}
}

// TestLazyPackageQueryDoesNotLoadImports pins the host-side baseline:
// indexing the entry package must not fan out into its imports.
func TestLazyPackageQueryDoesNotLoadImports(t *testing.T) {
	e := NewEngine(".")
	pkg, err := e.Package(context.Background(), "./testdata/lazypin/main")
	if err != nil {
		t.Fatalf("Package: %v", err)
	}
	if st := pkg.State(); st != runtime.Indexed {
		t.Fatalf("main state after Package = %v, want Indexed", st)
	}
	for _, path := range []string{lazyDepAPath, lazyDepBPath, lazyDepCPath, lazyChainMidPath, lazyChainLeafPath, lazyOddNamePath} {
		requirePackageAbsent(t, e, path)
	}
	for _, path := range []string{lazyDepAPath, lazyDepBPath, lazyDepCPath, lazyChainMidPath, lazyOddNamePath} {
		requireImportMaterialization(t, pkg, path, false)
	}
}

// TestLazyInitPin pins the host-side type/value member boundary: type
// queries materialize declarations without initialization, while value
// touches initialize and therefore surface the fixture's BOOM canary.
func TestLazyInitPin(t *testing.T) {
	ctx := context.Background()
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}

	t.Run("HostTypeQueryNeverInitializes", func(t *testing.T) {
		e := NewEngine(".")
		pkg, err := e.Package(ctx, "./testdata/lazypin/depb")
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		if st := pkg.State(); st != runtime.Indexed {
			t.Fatalf("depb state after Package = %v, want Indexed", st)
		}
		var found bool
		for _, d := range runtime.ConcreteIndex(pkg.Index).Decls {
			if d.Name == "T" {
				found = true
			}
		}
		if !found {
			t.Fatal("depb.T not in index")
		}
		if st := pkg.State(); st != runtime.Indexed {
			t.Errorf("depb state after index query = %v, want Indexed", st)
		}
	})

	t.Run("TypeMemberTouchStaysLazy", func(t *testing.T) {
		e := NewEngine(".")
		pkg, err := e.Package(ctx, "./testdata/lazypin/depb")
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		if _, err := runtime.Member(pkg, "T", stub); err != nil {
			t.Fatalf("Member(T): %v", err)
		}
		if st := pkg.State(); st != runtime.Indexed {
			t.Errorf("depb state after type member touch = %v, want Indexed", st)
		}
	})

	t.Run("ValueMemberTouchInitializes", func(t *testing.T) {
		e := NewEngine(".")
		pkg, err := e.Package(ctx, "./testdata/lazypin/depb")
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		if _, err := runtime.Member(pkg, "Touched", stub); err == nil || !strings.Contains(err.Error(), "BOOM") {
			t.Fatalf("Member(Touched): expected init BOOM panic, got %v", err)
		}
		if st := pkg.State(); st != runtime.Failed {
			t.Errorf("depb state after panicking init = %v, want Failed", st)
		}
	})

	t.Run("ScriptMethodTouchInitializes", func(t *testing.T) {
		for name, opts := range map[string][]Option{
			"normal": nil,
			"strict": []Option{WithStrictLazyCompile()},
		} {
			e := NewEngine(".", opts...)
			_, err := e.Run(ctx, "./testdata/lazypin/main", "MethodTouch")
			if err == nil || !strings.Contains(err.Error(), "BOOM") {
				t.Fatalf("%s MethodTouch: expected init BOOM panic, got %v", name, err)
			}
			requirePackageState(t, e, lazyDepBPath, runtime.Failed)
		}
	})

	t.Run("ScriptValueMemberTouchInitializes", func(t *testing.T) {
		for name, opts := range map[string][]Option{
			"normal": nil,
			"strict": []Option{WithStrictLazyCompile()},
		} {
			e := NewEngine(".", opts...)
			_, err := e.Run(ctx, "./testdata/lazypin/main", "ValueMemberTouch")
			if err == nil || !strings.Contains(err.Error(), "BOOM") {
				t.Fatalf("%s ValueMemberTouch: expected init BOOM panic, got %v", name, err)
			}
			requirePackageState(t, e, lazyDepBPath, runtime.Failed)
		}
	})
}
