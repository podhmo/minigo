package minigo

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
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

func lazyAllPackagePaths() []string {
	return []string{
		lazyMainPath,
		lazyDepAPath,
		lazyDepBPath,
		lazyDepCPath,
		lazyChainMidPath,
		lazyChainLeafPath,
		lazyOddNamePath,
	}
}

func lazyDirectImportPaths() []string {
	return []string{
		lazyDepAPath,
		lazyDepBPath,
		lazyDepCPath,
		lazyChainMidPath,
		lazyOddNamePath,
	}
}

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

func requireRunResult(t *testing.T, e *Engine, fn string, want int64, args ...runtime.Value) {
	t.Helper()
	got, err := e.Run(context.Background(), "./testdata/lazypin/main", fn, args...)
	if err != nil {
		t.Fatalf("Run(%s): %v", fn, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Run(%s) mismatch (-want +got):\n%s", fn, diff)
	}
}

func requireRunErrorContaining(t *testing.T, e *Engine, fn, want string, args ...runtime.Value) {
	t.Helper()
	_, err := e.Run(context.Background(), "./testdata/lazypin/main", fn, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Run(%s): expected error containing %q, got %v", fn, want, err)
	}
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
	materialized, _, found := runtime.PeekImportState(pkg, path)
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
	_, nameProbed, found := runtime.PeekImportState(pkg, path)
	if !found {
		t.Fatalf("package %s has no import ref for %s", pkg.Path, path)
	}
	if nameProbed {
		t.Errorf("import %s package name was probed; execution never qualified through a real-name import", path)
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

	wantResult              int64
	wantStates              map[string]runtime.State
	materializedMainImports []string
	chainImport             *bool

	compiled   []lazySymbol
	uncompiled []lazySymbol
	uncached   []lazySymbol

	checkTypeMethod bool
	allowNameProbes bool
}

func runLazyScenario(t *testing.T, opts []Option, sc lazyScenario) {
	t.Helper()
	e := NewEngine(".", opts...)
	requireRunResult(t, e, sc.fn, sc.wantResult, sc.args...)

	for path, state := range sc.wantStates {
		requirePackageState(t, e, path, state)
	}
	for _, path := range lazyAllPackagePaths() {
		if _, ok := sc.wantStates[path]; !ok {
			requirePackageAbsent(t, e, path)
		}
	}
	mainPkg := requireBuiltPackage(t, e, lazyMainPath)
	for _, path := range lazyDirectImportPaths() {
		want := slices.Contains(sc.materializedMainImports, path)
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
	// Globals.Get observes what execution cached without generating new
	// members. It must run before Member queries below, which materialize
	// the member they inspect.
	for _, sym := range sc.uncached {
		requireMemberNotCached(t, e, sym.pkg, sym.name)
	}
	for _, sym := range sc.compiled {
		requireSymbolCompile(t, e, sym.pkg, sym.name, true)
	}
	for _, sym := range sc.uncompiled {
		requireSymbolCompile(t, e, sym.pkg, sym.name, false)
	}
	if sc.checkTypeMethod {
		requireTypeMethodCompile(t, e, lazyDepBPath, "T", "M", false)
	}
}

func boolp(v bool) *bool { return &v }

type lazyMode struct {
	name string
	opts []Option
}

func lazyModes() []lazyMode {
	return []lazyMode{
		{name: "normal"},
		{name: "strict", opts: []Option{WithStrictLazyCompile()}},
	}
}

// TestLazyLoadingSuite is the cross-package inventory of lazy loading:
// which packages are located/indexed, which initializers execute, and
// which function symbols compile. The fixture deliberately keeps used
// and unused references in the same importing file, so file-level import
// granularity cannot hide an eager scan.
func TestLazyLoadingSuite(t *testing.T) {
	uncompiledTypeQueryPair := []lazySymbol{
		{lazyMainPath, "UseOnlyA"},
		{lazyMainPath, "TypeQueryOnly"},
	}
	uncachedOddGet := []lazySymbol{{lazyOddNamePath, "Get"}}

	scenarios := []lazyScenario{
		{
			name:       "use-only-direct-dependency",
			wantResult: 11,
			fn:         "UseOnlyA",
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepAPath: runtime.Ready,
			},
			materializedMainImports: []string{lazyDepAPath},
			compiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyDepAPath, "Next"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "TypeQueryOnly"},
				{lazyMainPath, "Branch"},
				{lazyMainPath, "UseChainMid"},
				{lazyDepAPath, "Uncalled"},
			},
		},
		{
			name:       "untaken-direct-branch",
			wantResult: 11,
			fn:         "Branch",
			args:       []runtime.Value{false},
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepAPath: runtime.Ready,
			},
			materializedMainImports: []string{lazyDepAPath},
			compiled: []lazySymbol{
				{lazyMainPath, "Branch"},
				{lazyDepAPath, "Next"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyMainPath, "TypeQueryOnly"},
				{lazyDepAPath, "Uncalled"},
			},
		},
		{
			name:       "direct-type-query",
			wantResult: 0,
			fn:         "TypeQueryOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepBPath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyDepBPath},
			compiled: []lazySymbol{
				{lazyMainPath, "TypeQueryOnly"},
			},
			uncompiled: []lazySymbol{
				{lazyMainPath, "UseOnlyA"},
				{lazyMainPath, "Branch"},
			},
			uncached: []lazySymbol{
				{lazyDepBPath, "Get"},
			},
			checkTypeMethod: true,
		},
		{
			name:       "real-name-type-query",
			wantResult: 0,
			fn:         "OddTypeOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath:    runtime.Ready,
				lazyOddNamePath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyOddNamePath},
			compiled: []lazySymbol{
				{lazyMainPath, "OddTypeOnly"},
			},
			uncompiled:      uncompiledTypeQueryPair,
			uncached:        uncachedOddGet,
			allowNameProbes: true,
		},
		{
			name:       "real-name-alias",
			wantResult: 0,
			fn:         "OddAlias",
			wantStates: map[string]runtime.State{
				lazyMainPath:    runtime.Ready,
				lazyOddNamePath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyOddNamePath},
			compiled: []lazySymbol{
				{lazyMainPath, "OddAlias"},
			},
			uncompiled:      uncompiledTypeQueryPair,
			uncached:        uncachedOddGet,
			allowNameProbes: true,
		},
		{
			name:       "real-name-promoted",
			wantResult: 0,
			fn:         "OddPromoted",
			wantStates: map[string]runtime.State{
				lazyMainPath:    runtime.Ready,
				lazyOddNamePath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyOddNamePath},
			compiled: []lazySymbol{
				{lazyMainPath, "OddPromoted"},
			},
			uncompiled:      uncompiledTypeQueryPair,
			uncached:        uncachedOddGet,
			allowNameProbes: true,
		},
		{
			name:       "real-name-deferred-conversion",
			wantResult: 10,
			fn:         "Convert",
			wantStates: map[string]runtime.State{
				lazyMainPath:    runtime.Ready,
				lazyOddNamePath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyOddNamePath},
			compiled: []lazySymbol{
				{lazyMainPath, "Convert"},
			},
			uncached: []lazySymbol{
				{lazyOddNamePath, "Get"},
			},
			allowNameProbes: true,
		},
		{
			name:       "direct-deferred-conversion",
			wantResult: 10,
			fn:         "ConvertDirect",
			wantStates: map[string]runtime.State{
				lazyMainPath: runtime.Ready,
				lazyDepBPath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyDepBPath},
			compiled: []lazySymbol{
				{lazyMainPath, "ConvertDirect"},
			},
			uncached: []lazySymbol{
				{lazyDepBPath, "Get"},
			},
		},
		{
			name:       "transitive-simple-call",
			wantResult: 1,
			fn:         "UseChainMid",
			wantStates: map[string]runtime.State{
				lazyMainPath:     runtime.Ready,
				lazyChainMidPath: runtime.Ready,
			},
			materializedMainImports: []string{lazyChainMidPath},
			chainImport:             boolp(false),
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
			name:       "untaken-transitive-branch",
			wantResult: 2,
			fn:         "ChainBranch",
			args:       []runtime.Value{false},
			wantStates: map[string]runtime.State{
				lazyMainPath:     runtime.Ready,
				lazyChainMidPath: runtime.Ready,
			},
			materializedMainImports: []string{lazyChainMidPath},
			chainImport:             boolp(false),
			compiled: []lazySymbol{
				{lazyMainPath, "ChainBranch"},
				{lazyChainMidPath, "Branch"},
			},
			uncompiled: []lazySymbol{
				{lazyChainMidPath, "Simple"},
				{lazyChainMidPath, "TypeOnly"},
			},
		},
		{
			name:       "transitive-type-query",
			wantResult: 0,
			fn:         "ChainTypeOnly",
			wantStates: map[string]runtime.State{
				lazyMainPath:      runtime.Ready,
				lazyChainMidPath:  runtime.Ready,
				lazyChainLeafPath: runtime.Indexed,
			},
			materializedMainImports: []string{lazyChainMidPath},
			chainImport:             boolp(true),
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

	for _, mode := range lazyModes() {
		for _, sc := range scenarios {
			t.Run(mode.name+"/"+sc.name, func(t *testing.T) {
				runLazyScenario(t, mode.opts, sc)
			})
		}
	}
}

// TestLazyLoadingTakenBranches proves that the dependency edge pinned as
// unused in the first run is really present: taking the same branch in the
// same Engine reaches the canary package and surfaces its init panic.
func TestLazyLoadingTakenBranches(t *testing.T) {
	cases := []struct {
		name       string
		fn         string
		firstWant  int64
		boom       string
		failedPath string
	}{
		{"direct", "Branch", 11, "BOOM: depc initialized", lazyDepCPath},
		{"transitive", "ChainBranch", 2, "BOOM: chainleaf initialized", lazyChainLeafPath},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				e := NewEngine(".", mode.opts...)
				requireRunResult(t, e, tc.fn, tc.firstWant, false)
				requirePackageAbsent(t, e, tc.failedPath)

				requireRunErrorContaining(t, e, tc.fn, tc.boom, true)
				requirePackageState(t, e, tc.failedPath, runtime.Failed)
			})
		}
	}
}

// TestLazyLoadingSameEngineInitialization separates package initialization
// from per-call execution: a repeated value call continues the package
// global, and a prior type-only query does not count as initialization.
func TestLazyLoadingSameEngineInitialization(t *testing.T) {
	for _, mode := range lazyModes() {
		t.Run(mode.name+"/repeat-value-call", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunResult(t, e, "UseOnlyA", 11)
			requireRunResult(t, e, "UseOnlyA", 12)
			requirePackageState(t, e, lazyDepAPath, runtime.Ready)
		})
		t.Run(mode.name+"/type-query-then-method", func(t *testing.T) {
			e := NewEngine(".", mode.opts...)
			requireRunResult(t, e, "TypeQueryOnly", 0)
			requirePackageState(t, e, lazyDepBPath, runtime.Indexed)

			requireRunErrorContaining(t, e, "MethodTouch", "BOOM: depb initialized")
			requirePackageState(t, e, lazyDepBPath, runtime.Failed)
		})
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
	for _, path := range lazyAllPackagePaths() {
		if path != lazyMainPath {
			requirePackageAbsent(t, e, path)
		}
	}
	for _, path := range lazyDirectImportPaths() {
		requireImportMaterialization(t, pkg, path, false)
		requireImportNameNotProbed(t, pkg, path)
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
