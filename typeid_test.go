package minigo

import (
	"go/ast"
	"go/token"
	"io/fs"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	stdatomic "github.com/podhmo/minigo/internal/stdlib/atomic"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// the M4-3a counterexamples: typedefs that share carriers or shapes but
// name different types must key differently, and typedefs minted through
// different synthesis paths for the SAME type must key alike.

func hostPtrTd(name string, new func() any) *runtime.TypeDef {
	// what vm.hostTypedefOf mints for a named host struct type.
	return &runtime.TypeDef{
		Kind: runtime.KindPointer,
		Elem: &runtime.TypeDef{Name: name, Kind: runtime.KindStruct, HostNew: new},
	}
}

func srcTd(pkg *runtime.Package, file *syntax.File, pos token.Pos, name string) *runtime.TypeDef {
	return &runtime.TypeDef{
		Kind: runtime.KindStruct,
		Pkg:  pkg,
		File: file,
		Spec: &ast.TypeSpec{Doc: nil, Name: &ast.Ident{Name: name, NamePos: pos}, Type: &ast.StructType{}},
	}
}

func TestTypeIDHostKeyIsTheRepresentedType(t *testing.T) {
	e := NewEngine(".")

	// atomic.Value and atomic.Pointer[T] share the *stdatomic.AtomicBox carrier:
	// the key comes from the declared represented name, not the box.
	vtd := hostType("sync/atomic.Value", func() any { return &stdatomic.AtomicBox{} })
	ptd := &runtime.TypeDef{
		Name: "sync/atomic.Pointer", Kind: runtime.KindStruct,
		TParams: []string{"T"}, Binds: map[string]runtime.Value{"T": runtime.BasicTypedef("int")},
		HostNew: func() any { return &stdatomic.AtomicBox{} },
	}
	if diff := cmp.Diff(false, e.typeIDOf(vtd) == e.typeIDOf(ptd)); diff != "" {
		t.Errorf("Value vs Pointer key%s", diff)
	}

	// and Pointer[int] vs Pointer[string] differ only in their args.
	ps := &runtime.TypeDef{
		Name: "sync/atomic.Pointer", Kind: runtime.KindStruct,
		TParams: []string{"T"}, Binds: map[string]runtime.Value{"T": runtime.BasicTypedef("string")},
		HostNew: func() any { return &stdatomic.AtomicBox{} },
	}
	if e.typeIDOf(ptd) == e.typeIDOf(ps) {
		t.Errorf("Pointer[int] and Pointer[string] key alike: %q", e.typeIDOf(ptd))
	}

	// timerChanBox and afterFuncTimer are different carriers for the
	// same represented *time.Timer — and a *time.Timer synthesized the
	// ordinary way keys alike: one interned type per represented type.
	a := e.typeIDOf(hostPtrTd("minigo.timerChanBox", func() any { return &timerChanBox{} }))
	b := e.typeIDOf(hostPtrTd("minigo.afterFuncTimer", func() any { return &afterFuncTimer{} }))
	if a != b {
		t.Errorf("timer proxies key differently:\n a=%q\n b=%q", a, b)
	}
	c := e.typeIDOf(hostPtrTd("time.Timer", func() any { return &time.Timer{} }))
	if a != c {
		t.Errorf("proxy *time.Timer keys differently from the real one:\n a=%q\n c=%q", a, c)
	}
	// ...and the carrier must not double-wrap: **time.Timer is another
	// type with a key of its own.
	pp := &runtime.TypeDef{Kind: runtime.KindPointer,
		Elem: hostPtrTd("time.Timer", func() any { return &time.Timer{} })}
	if a == e.typeIDOf(pp) {
		t.Errorf("**time.Timer keys like *time.Timer: %q", a)
	}
}

func TestTypeIDSourceKeyCarriesVersionAndArgs(t *testing.T) {
	e := NewEngine(".")
	pkg := &runtime.Package{Path: "example.com/mod"}
	f1, f2 := &syntax.File{}, &syntax.File{}

	a := srcTd(pkg, f1, 10, "S")
	// the same decl in the same parse keys alike.
	if e.typeIDOf(a) != e.typeIDOf(srcTd(pkg, f1, 10, "S")) {
		t.Errorf("same decl, same parse keys differently")
	}
	// a re-parse is a new source version: same pos, different File.
	if e.typeIDOf(a) == e.typeIDOf(srcTd(pkg, f2, 10, "S")) {
		t.Errorf("different parses key alike: %q", e.typeIDOf(a))
	}
	// a different decl position is a different type.
	if e.typeIDOf(a) == e.typeIDOf(srcTd(pkg, f1, 20, "S")) {
		t.Errorf("different decl positions key alike: %q", e.typeIDOf(a))
	}
	// a different package path is a different type.
	if e.typeIDOf(a) == e.typeIDOf(srcTd(&runtime.Package{Path: "other"}, f1, 10, "S")) {
		t.Errorf("different package paths key alike")
	}
	// type args distinguish instantiations of one decl.
	intB := map[string]runtime.Value{"T": runtime.BasicTypedef("int")}
	strB := map[string]runtime.Value{"T": runtime.BasicTypedef("string")}
	gi := &runtime.TypeDef{Kind: runtime.KindStruct, Pkg: pkg, File: f1, Spec: a.Spec, TParams: []string{"T"}, Binds: intB}
	gs := &runtime.TypeDef{Kind: runtime.KindStruct, Pkg: pkg, File: f1, Spec: a.Spec, TParams: []string{"T"}, Binds: strB}
	if e.typeIDOf(gi) == e.typeIDOf(gs) {
		t.Errorf("G[int] and G[string] key alike: %q", e.typeIDOf(gi))
	}
	// ...while a bare G and G[int] differ too (unbound vs bound).
	gb := &runtime.TypeDef{Kind: runtime.KindStruct, Pkg: pkg, File: f1, Spec: a.Spec, TParams: []string{"T"}}
	if e.typeIDOf(gi) == e.typeIDOf(gb) {
		t.Errorf("G and G[int] key alike: %q", e.typeIDOf(gi))
	}
}

func TestTypeIDAnonymousIsStructural(t *testing.T) {
	e := NewEngine(".")
	pkg := &runtime.Package{Path: "example.com/mod"}
	f := &syntax.File{}
	s := srcTd(pkg, f, 10, "S")
	r := srcTd(pkg, f, 20, "R")

	ps := &runtime.TypeDef{Kind: runtime.KindPointer, Elem: s}
	// same element → same key.
	if e.typeIDOf(ps) != e.typeIDOf(&runtime.TypeDef{Kind: runtime.KindPointer, Elem: s}) {
		t.Errorf("two *S typedefs key differently")
	}
	// different element → different key.
	if e.typeIDOf(ps) == e.typeIDOf(&runtime.TypeDef{Kind: runtime.KindPointer, Elem: r}) {
		t.Errorf("*S and *R key alike: %q", e.typeIDOf(ps))
	}
	// different kind over the same element → different key.
	if e.typeIDOf(ps) == e.typeIDOf(&runtime.TypeDef{Kind: runtime.KindSlice, Elem: s}) {
		t.Errorf("*S and []S key alike")
	}
	// a host element composes the same way.
	hp := &runtime.TypeDef{Kind: runtime.KindPointer, Elem: vtdForKey(t, e)}
	if string(e.typeIDOf(hp)) == "" {
		t.Errorf("anonymous ptr over host elem produced no key")
	}
	// an anonymous typedef inside a generic function inherits the
	// enclosing Binds as resolution context — NOT its own arguments:
	// `use[[]int]` inside wrap[int] and wrap[string] is one type and
	// must share its instantiation-cache key.
	withBinds := func(bv runtime.Value) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind:  runtime.KindSlice,
			Elem:  runtime.BasicTypedef("int"),
			Binds: map[string]runtime.Value{"T": bv},
		}
	}
	if a, b := e.typeIDOf(withBinds(runtime.BasicTypedef("int"))), e.typeIDOf(withBinds(runtime.BasicTypedef("string"))); a != b {
		t.Errorf("enclosing generic's binds split an anonymous typedef's key: %q vs %q", a, b)
	}
}

// the elem-composed key keeps the parts TypeDef has no slot for — an
// array's length and a map's key — or [3]T/[4]T and map[string]T/
// map[int]T collide (Devin Review on the host map/array elem work).
func TestTypeIDAnonCompositeKeepsLenAndKey(t *testing.T) {
	e := NewEngine(".")
	elem := hostbridge.HostPkgElemTypedef(reflect.TypeOf(time.Duration(0)))
	arr := func(n int) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindArray,
			Elem: elem,
			Anon: &ast.ArrayType{
				Len: &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(n)},
				Elt: ast.NewIdent("Duration"),
			},
		}
	}
	if diff := cmp.Diff(false, e.typeIDOf(arr(3)) == e.typeIDOf(arr(4))); diff != "" {
		t.Errorf("[3]T and [4]T key alike (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(false, e.typeIDOf(arr(3)) == e.typeIDOf(&runtime.TypeDef{
		Kind: runtime.KindSlice,
		Elem: elem,
		Anon: &ast.ArrayType{Elt: ast.NewIdent("Duration")},
	})); diff != "" {
		t.Errorf("[3]T and []T key alike (-want +got):\n%s", diff)
	}
	mk := func(key string) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindMap,
			Elem: elem,
			Anon: &ast.MapType{
				Key:   ast.NewIdent(key),
				Value: ast.NewIdent("Duration"),
			},
		}
	}
	if diff := cmp.Diff(false, e.typeIDOf(mk("string")) == e.typeIDOf(mk("int"))); diff != "" {
		t.Errorf("map[string]T and map[int]T key alike (-want +got):\n%s", diff)
	}
	if got := e.typeIDOf(mk("string")); got != e.typeIDOf(mk("string")) {
		t.Errorf("same map typedef keys differently: %v vs %v", got, e.typeIDOf(mk("string")))
	}
}

// vtdForKey is the Value-typedef for the anonymous-composition case.
func vtdForKey(t *testing.T, e *Engine) *runtime.TypeDef {
	t.Helper()
	return hostType("sync/atomic.Value", func() any { return &stdatomic.AtomicBox{} })
}

// M4-7a: a deferred fact's answer keeps the expression's own shape —
// `*int` is a pointer typedef (resolveTypeRef's reference resolution
// strips the star), and parens count their inner star the same way.
func TestDeferredTypeOfKeepsPointerShape(t *testing.T) {
	e := NewEngine(".")
	ctx := &runtime.TypeDef{Pkg: &runtime.Package{Path: "main"}}
	for name, expr := range map[string]ast.Expr{
		"star":  &ast.StarExpr{X: ast.NewIdent("int")},
		"paren": &ast.ParenExpr{X: &ast.StarExpr{X: ast.NewIdent("int")}},
	} {
		td, err := e.td.DeferredTypeOf(&bytecode.CallSite{Expr: expr}, ctx)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if td.Kind != runtime.KindPointer {
			t.Fatalf("%s: resolved to %v, want a pointer typedef", name, td.Kind)
		}
	}
	td, err := e.td.DeferredTypeOf(&bytecode.CallSite{Expr: ast.NewIdent("int")}, ctx)
	if err != nil {
		t.Fatalf("ident: %v", err)
	}
	if td.Kind == runtime.KindPointer {
		t.Fatalf("plain ident gained a pointer layer")
	}
	// **int: the inner pointer's Anon is the `*int` expr — tagging every
	// level with the whole `**int` tree would make TypIdentical equate
	// the result with its own element.
	inner := &ast.StarExpr{X: ast.NewIdent("int")}
	outer := &ast.StarExpr{X: inner}
	dd, err := e.td.DeferredTypeOf(&bytecode.CallSite{Expr: outer}, ctx)
	if err != nil {
		t.Fatalf("starstar: %v", err)
	}
	el := dd.Elem
	if el == nil || el.Kind != runtime.KindPointer {
		t.Fatalf("**int's element is %v, want a pointer typedef", dd.Elem)
	}
	if dd.Anon != ast.Expr(outer) || el.Anon != ast.Expr(inner) {
		t.Fatalf("pointer levels carry the wrong syntax trees")
	}
	if runtime.TypIdentical(dd, el) {
		t.Fatalf("**int reads identical to its *int element")
	}
	// a pointer over a local type keeps the decl-scope snapshot so its
	// spelling matches pointers minted by typeExpr.
	ltd := &runtime.TypeDef{Kind: runtime.KindNamedBasic, Name: "L"}
	lctx := &runtime.TypeDef{Pkg: ctx.Pkg, LocalTypes: map[string]*runtime.TypeDef{"L": ltd}}
	lp, err := e.td.DeferredTypeOf(&bytecode.CallSite{Expr: &ast.StarExpr{X: ast.NewIdent("L")}}, lctx)
	if err != nil {
		t.Fatalf("local star: %v", err)
	}
	if lp.LocalTypes["L"] != ltd {
		t.Fatalf("*L dropped the local-type snapshot")
	}
}

// the M4-3b contract: one session holds ONE canonical descriptor per
// TypeID, and a forked session's table never aliases the parent's.
func TestInternTypedef(t *testing.T) {
	e := NewEngine(".")

	a := hostPtrTd("minigo.timerChanBox", func() any { return &timerChanBox{} })
	b := hostPtrTd("minigo.afterFuncTimer", func() any { return &afterFuncTimer{} })
	if e.internTypedef(a) != e.internTypedef(b) {
		t.Error("two carriers of *time.Timer did not converge on one typedef")
	}
	// the winner is stable across repeated queries.
	if e.internTypedef(b) != e.internTypedef(a) {
		t.Error("the interned winner changed between queries")
	}

	// a typedef with no identity passes through uninterned.
	bare := &runtime.TypeDef{Kind: runtime.KindStruct}
	if e.internTypedef(bare) != bare {
		t.Error("unidentifiable typedef was interned")
	}

	// a forked session holds its own table: same identity, own winner.
	s := e.NewSession()
	sa := hostPtrTd("time.Timer", func() any { return &time.Timer{} })
	if got := s.internTypedef(sa); got != sa {
		t.Error("the session inherited its parent's interned typedef")
	}
	// ...and interning there does not rewrite the parent's winner.
	if e.internTypedef(a) != a {
		t.Error("session interning rewrote the parent's table")
	}
}

// M4-3c: a bound typedef is the canonical descriptor for its TypeID —
// a synthesized twin (hostTypedefOf-shaped) resolves to it through
// internTypedef, so the bind entry and the synth entry meet.
func TestInternTypedefBoundConverges(t *testing.T) {
	e := NewEngine(".")
	bound := hostType("example.com/x.Widget", func() any { return &strings.Builder{} })
	e.Bind("example.com/x", map[string]runtime.Value{"Widget": bound})

	twin := hostType("example.com/x.Widget", func() any { return &strings.Builder{} })
	if got := e.internTypedef(twin); got != bound {
		t.Errorf("synthesized twin did not converge on the bound typedef: %p vs %p", got, bound)
	}
}

// two packages can share a package-name and a type-name: identity is
// the owning package's PATH, not the name's spelling.
func TestInternTypedefSameNamedPackagesStayDistinct(t *testing.T) {
	e := NewEngine(".")
	a := &runtime.TypeDef{Name: "dup.T", Kind: runtime.KindStruct,
		Pkg: &runtime.Package{Path: "example.com/a/dup", Name: "dup"}}
	b := &runtime.TypeDef{Name: "dup.T", Kind: runtime.KindStruct,
		Pkg: &runtime.Package{Path: "example.com/b/dup", Name: "dup"}}
	if e.typeIDOf(a) == e.typeIDOf(b) {
		t.Fatalf("same-named types of different packages share a key: %q", e.typeIDOf(a))
	}
	if e.internTypedef(a) == e.internTypedef(b) {
		t.Error("different packages' same-named typedefs interned together")
	}
}

// a re-Bind of the same type re-registers the descriptor: the newer
// typedef becomes canonical and the package sees it.
func TestInternTypedefRebindRefreshes(t *testing.T) {
	e := NewEngine(".")
	first := hostType("example.com/x.Widget", func() any { return &strings.Builder{} })
	second := hostType("example.com/x.Widget", func() any { return &strings.Reader{} })
	e.Bind("example.com/x", map[string]runtime.Value{"Widget": first})
	e.Bind("example.com/x", map[string]runtime.Value{"Widget": second})
	if e.internTypedef(first) != second {
		t.Error("re-Bound typedef did not become canonical")
	}
}

// two publishes may interleave interning: bindPublishLocked runs under
// e.mu but bindInternTypedefs spells TypeIDs outside it. An older
// publish whose interning lands after a newer one must not roll the
// TypeID back to its descriptor.
func TestInternTypedefStragglerRebindKeepsNewest(t *testing.T) {
	e := NewEngine(".")
	first := hostType("example.com/x.Widget", func() any { return &strings.Builder{} })
	second := hostType("example.com/x.Widget", func() any { return &strings.Reader{} })
	p1 := e.bindTable("example.com/x", map[string]runtime.Value{"Widget": first})
	p2 := e.bindTable("example.com/x", map[string]runtime.Value{"Widget": second})
	e.mu.Lock()
	keys1, seq1 := e.bindPublishLocked("example.com/x", p1)
	keys2, seq2 := e.bindPublishLocked("example.com/x", p2)
	e.mu.Unlock()
	// the newer bind's interning reaches the table before the older's
	e.bindInternTypedefs(p2, keys2, seq2)
	e.bindInternTypedefs(p1, keys1, seq1)
	if diff := cmp.Diff(true, e.internTypedef(first) == second); diff != "" {
		t.Errorf("straggling older bind rolled the interned typedef back (-want +got):\n%s", diff)
	}
}

// Two functions' same-named local types are different types: the anon
// composite `[]L` must not collide on their shared spelling, or an
// instance cache keyed on it binds the wrong local decl.
func TestTypeIDAnonLocalLeafsDistinct(t *testing.T) {
	e := NewEngine(".")
	pkg := &runtime.Package{Path: "example.com/mod"}
	f := &syntax.File{}
	localTd := func(pos token.Pos, name string) *runtime.TypeDef {
		l := srcTd(pkg, f, pos, name)
		l.Name, l.Local = name, true
		return l
	}
	localSlice := func(pos token.Pos) *runtime.TypeDef {
		l := localTd(pos, "L")
		return &runtime.TypeDef{
			Kind: runtime.KindSlice, Pkg: pkg, File: f,
			Anon:       &ast.ArrayType{Elt: ast.NewIdent("L")},
			LocalTypes: map[string]*runtime.TypeDef{"L": l},
		}
	}
	if e.typeIDOf(localSlice(10)) == e.typeIDOf(localSlice(20)) {
		t.Errorf("[]L keys alike across decl sites: %q", e.typeIDOf(localSlice(10)))
	}
	once := e.typeIDOf(localSlice(10))
	if e.typeIDOf(localSlice(10)) != once {
		t.Error("same local decl keys differently")
	}
	// locals in scope do not disturb leafs that don't use them.
	leaf := func(lts map[string]*runtime.TypeDef) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindSlice, Pkg: pkg, File: f,
			Anon:       &ast.ArrayType{Elt: ast.NewIdent("int")},
			LocalTypes: lts,
		}
	}
	if a, b := e.typeIDOf(leaf(nil)), e.typeIDOf(leaf(map[string]*runtime.TypeDef{"L": srcTd(pkg, f, 10, "L")})); a != b {
		t.Errorf("[]int keys differ by unused locals: %q vs %q", a, b)
	}
	// a local bound differently across instantiations is a different
	// leaf: `type L []T` inside f[int] and f[string].
	boundSlice := func(t runtime.Value) *runtime.TypeDef {
		l := localTd(10, "L")
		l.Binds = map[string]runtime.Value{"T": t}
		l.OuterArgs = []runtime.Value{t}
		return &runtime.TypeDef{
			Kind: runtime.KindSlice, Pkg: pkg, File: f,
			Anon:       &ast.ArrayType{Elt: ast.NewIdent("L")},
			LocalTypes: map[string]*runtime.TypeDef{"L": l},
		}
	}
	if e.typeIDOf(boundSlice(runtime.BasicTypedef("int"))) == e.typeIDOf(boundSlice(runtime.BasicTypedef("string"))) {
		t.Errorf("[]L keys alike across instantiation binds: %q", e.typeIDOf(boundSlice(runtime.BasicTypedef("int"))))
	}
	// a member name matching a local type is not a type reference:
	// `map[string]x.L` keys by its element alone.
	memberKey := func(lts map[string]*runtime.TypeDef) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindMap, Pkg: pkg, File: f,
			Anon: &ast.MapType{
				Key:   ast.NewIdent("string"),
				Value: &ast.SelectorExpr{X: ast.NewIdent("x"), Sel: ast.NewIdent("L")},
			},
			LocalTypes: lts,
		}
	}
	if a, b := e.typeIDOf(memberKey(nil)), e.typeIDOf(memberKey(map[string]*runtime.TypeDef{"L": srcTd(pkg, f, 10, "L")})); a != b {
		t.Errorf("map[string]x.L keys differ by member-name lookalike: %q vs %q", a, b)
	}
	// a local alias is transparent: `[]A` with `type A = int` keys as
	// `[]int`.
	aliasTd := srcTd(pkg, f, 10, "A")
	aliasTd.Kind = runtime.KindAlias
	aliasTd.Anon = ast.NewIdent("int")
	if a, b := e.typeIDOf(leaf(nil)), e.typeIDOf(&runtime.TypeDef{
		Kind: runtime.KindSlice, Pkg: pkg, File: f,
		Anon:       &ast.ArrayType{Elt: ast.NewIdent("A")},
		LocalTypes: map[string]*runtime.TypeDef{"A": aliasTd},
	}); a != b {
		t.Errorf("[]A with local alias A=int keys unlike []int: %q vs %q", a, b)
	}
	// a function parameter name matching a local type is not a type
	// reference: `func(L int)` keys like `func(x int)`.
	paramFn := func(param string, lts map[string]*runtime.TypeDef) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindFunc, Pkg: pkg, File: f,
			Anon: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{
				{Names: []*ast.Ident{ast.NewIdent(param)}, Type: ast.NewIdent("int")},
			}}},
			LocalTypes: lts,
		}
	}
	if a, b := e.typeIDOf(paramFn("x", nil)), e.typeIDOf(paramFn("L", map[string]*runtime.TypeDef{"L": srcTd(pkg, f, 10, "L")})); a != b {
		t.Errorf("func(L int) keys unlike func(x int): %q vs %q", a, b)
	}
	// an embedded field's name is the type name as written: `struct{A}`
	// is not `struct{T}` even when A is an alias for T, and two aliases
	// of one target differ too.
	embed := func(name string, pos token.Pos) *runtime.TypeDef {
		a := srcTd(pkg, f, pos, name)
		a.Kind = runtime.KindAlias
		a.Anon = ast.NewIdent("int")
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: pkg, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Type: ast.NewIdent(name)},
			}}},
			LocalTypes: map[string]*runtime.TypeDef{name: a},
		}
	}
	if a, b := e.typeIDOf(embed("A", 10)), e.typeIDOf(embed("A2", 20)); a == b {
		t.Errorf("struct{A} and struct{A2} key alike: %q", a)
	}
	// ...but two `type A = int` decls name one field type: alias decl
	// sites are identity-irrelevant.
	if a, b := e.typeIDOf(embed("A", 10)), e.typeIDOf(embed("A", 30)); a != b {
		t.Errorf("struct{A} keys differ across alias decl sites: %q vs %q", a, b)
	}
	// ...but an unexported embedded name is locked to its declaring
	// package: same-named packages at different import paths embed
	// different `a`s.
	embedUnexported := func(p *runtime.Package) *runtime.TypeDef {
		a := srcTd(p, f, 10, "a")
		a.Kind = runtime.KindAlias
		a.Anon = ast.NewIdent("int")
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: p, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Type: ast.NewIdent("a")},
			}}},
			LocalTypes: map[string]*runtime.TypeDef{"a": a},
		}
	}
	p1 := &runtime.Package{Path: "one/p", Name: "p"}
	p2 := &runtime.Package{Path: "two/p", Name: "p"}
	if a, b := e.typeIDOf(embedUnexported(p1)), e.typeIDOf(embedUnexported(p2)); a == b {
		t.Errorf("struct{a} collides across same-named packages: %q", a)
	}
	// a package-level unexported embed (no LocalTypes leaf) locks too.
	pkgLevelEmbed := func(p *runtime.Package) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: p, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Type: ast.NewIdent("a")},
			}}},
		}
	}
	if a, b := e.typeIDOf(pkgLevelEmbed(p1)), e.typeIDOf(pkgLevelEmbed(p2)); a == b {
		t.Errorf("package-level struct{a} collides across same-named packages: %q", a)
	}
	if a, b := e.typeIDOf(pkgLevelEmbed(p1)), e.typeIDOf(pkgLevelEmbed(p1)); a != b {
		t.Errorf("same-package struct{a} keys differ: %q vs %q", a, b)
	}
	// a universe-scope name is not package-locked: `struct{int}` is one
	// type in every package.
	embedInt := func(p *runtime.Package) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: p, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Type: ast.NewIdent("int")},
			}}},
		}
	}
	if a, b := e.typeIDOf(embedInt(p1)), e.typeIDOf(embedInt(p2)); a != b {
		t.Errorf("struct{int} keys differ across packages: %q vs %q", a, b)
	}
	// a bound type parameter is transparent: `[]T` under T=struct{int}
	// is `[]struct{int}` — the bound typedef spells the leaf.
	sliceOf := func(elt ast.Expr) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindSlice, Pkg: p1, File: f,
			Anon: &ast.ArrayType{Elt: elt},
		}
	}
	bound := sliceOf(ast.NewIdent("T"))
	bound.Binds = map[string]runtime.Value{"T": embedInt(p1)}
	if a, b := e.typeIDOf(bound), e.typeIDOf(sliceOf(&ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
		{Type: ast.NewIdent("int")},
	}}})); a != b {
		t.Errorf("[]T bound to struct{int} keys unlike []struct{int}: %q vs %q", a, b)
	}
	// two function-local aliases of the same name in one package embed
	// different fields: `a = int` and `a = string` are not one type.
	embedAliasOf := func(target string) *runtime.TypeDef {
		a := srcTd(p1, f, 10, "a")
		a.Kind = runtime.KindAlias
		a.Anon = ast.NewIdent(target)
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: p1, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Type: ast.NewIdent("a")},
			}}},
			LocalTypes: map[string]*runtime.TypeDef{"a": a},
		}
	}
	if a, b := e.typeIDOf(embedAliasOf("int")), e.typeIDOf(embedAliasOf("string")); a == b {
		t.Errorf("struct{a} collides across alias targets in one package: %q", a)
	}
	// a package that shadows a universe name embeds ITS decl, not the
	// builtin: `type int string` + struct{int} is not builtin struct{int}.
	pShadow := &runtime.Package{Path: "shadow/p", Name: "p", PackageImage: runtime.PackageImage{Index: &index.Index{
		Types: map[string]*index.TypeDeclInfo{"int": {Decl: &index.Decl{
			Spec: &ast.TypeSpec{Type: ast.NewIdent("string")},
		}}},
	}}}
	if a, b := e.typeIDOf(embedInt(pShadow)), e.typeIDOf(embedInt(p1)); a == b {
		t.Errorf("struct{int} collides with package-shadowed int: %q", a)
	}
	// a package-level `type a = int` and a function-local `a = int` in
	// the same package name one embedded field — the keys converge.
	pAlias := &runtime.Package{Path: p1.Path, Name: "p", PackageImage: runtime.PackageImage{Index: &index.Index{
		Types: map[string]*index.TypeDeclInfo{"a": {Decl: &index.Decl{
			Spec: &ast.TypeSpec{Assign: 1, Type: ast.NewIdent("int")},
		}}},
	}}}
	embedPkgAlias := &runtime.TypeDef{
		Kind: runtime.KindStruct, Pkg: pAlias, File: f,
		Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
			{Type: ast.NewIdent("a")},
		}}},
	}
	if a, b := e.typeIDOf(embedPkgAlias), e.typeIDOf(embedAliasOf("int")); a != b {
		t.Errorf("package alias a=int and local alias a=int key differently: %q vs %q", a, b)
	}
	// a generic package alias instantiates like a local one — its
	// parameter names must not resolve against the package (the `Y`
	// decl here) nor be left unbound.
	pairBody := &ast.IndexListExpr{X: ast.NewIdent("Pair"), Indices: []ast.Expr{ast.NewIdent("Y"), ast.NewIdent("X")}}
	genSpec := &ast.TypeSpec{
		Assign: 1, Type: pairBody,
		TypeParams: &ast.FieldList{List: []*ast.Field{
			{Names: []*ast.Ident{ast.NewIdent("X"), ast.NewIdent("Y")}, Type: ast.NewIdent("any")},
		}},
	}
	pGen := &runtime.Package{Path: p1.Path, Name: "p", PackageImage: runtime.PackageImage{Index: &index.Index{
		Types: map[string]*index.TypeDeclInfo{
			"G": {Decl: &index.Decl{Spec: genSpec}},
			"Y": {Decl: &index.Decl{Spec: &ast.TypeSpec{Type: ast.NewIdent("int")}}},
		},
	}}}
	sliceGen := &ast.ArrayType{Elt: &ast.IndexListExpr{X: ast.NewIdent("G"), Indices: []ast.Expr{ast.NewIdent("int"), ast.NewIdent("string")}}}
	pkgSide := &runtime.TypeDef{Kind: runtime.KindSlice, Pkg: pGen, File: f, Anon: sliceGen}
	localAlias := &runtime.TypeDef{
		Kind: runtime.KindAlias, Pkg: pGen, File: f,
		Anon: pairBody, TParams: []string{"X", "Y"}, TConstraints: []ast.Expr{ast.NewIdent("any"), ast.NewIdent("any")},
	}
	localSide := &runtime.TypeDef{
		Kind: runtime.KindSlice, Pkg: pGen, File: f, Anon: sliceGen,
		LocalTypes: map[string]*runtime.TypeDef{"G": localAlias},
	}
	if a, b := e.typeIDOf(pkgSide), e.typeIDOf(localSide); a != b {
		t.Errorf("generic package alias and local alias key differently: %q vs %q", a, b)
	}
	// an unnamed func parameter's type is not an embedded field:
	// `func(A)` with `type A = int` keys like `func(int)` and `func(x A)`.
	anonFn := func(elt ast.Expr, lts map[string]*runtime.TypeDef) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindFunc, Pkg: pkg, File: f,
			Anon: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{
				{Type: elt},
			}}},
			LocalTypes: lts,
		}
	}
	aliases := map[string]*runtime.TypeDef{"A": aliasTd}
	if a, b := e.typeIDOf(anonFn(ast.NewIdent("int"), nil)), e.typeIDOf(anonFn(ast.NewIdent("A"), aliases)); a != b {
		t.Errorf("func(A) keys unlike func(int): %q vs %q", a, b)
	}
	// a declared (named) field of an alias type does unfold —
	// `struct{x A}` is `struct{x int}`.
	namedFld := func(elt ast.Expr, lts map[string]*runtime.TypeDef) *runtime.TypeDef {
		return &runtime.TypeDef{
			Kind: runtime.KindStruct, Pkg: pkg, File: f,
			Anon: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				{Names: []*ast.Ident{ast.NewIdent("x")}, Type: elt},
			}}},
			LocalTypes: lts,
		}
	}
	if a, b := e.typeIDOf(namedFld(ast.NewIdent("int"), nil)), e.typeIDOf(namedFld(ast.NewIdent("A"), map[string]*runtime.TypeDef{"A": aliasTd})); a != b {
		t.Errorf("struct{x A} keys unlike struct{x int}: %q vs %q", a, b)
	}
}

// M4-6b: the compiled-instantiation key identifies the declaration plus
// each bind's TypeID — copies of one type share a chunk — with pointer
// fallbacks for un-internable typedefs and "" for non-typedef binds.
func TestInstKeyTypeID(t *testing.T) {
	e := NewEngine(".")
	decl := &ast.FuncDecl{}
	file := &syntax.File{}

	sliceOfInt := func() *runtime.TypeDef {
		return &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: ast.NewIdent("int")}}
	}
	mkFn := func(binds map[string]runtime.Value) *runtime.Function {
		return &runtime.Function{Decl: decl, File: file, Name: "f", Binds: binds}
	}

	// distinct typedef objects of one type share the key — the intern
	// table's whole point.
	ka := e.instKey(mkFn(map[string]runtime.Value{"T": sliceOfInt()}))
	kb := e.instKey(mkFn(map[string]runtime.Value{"T": sliceOfInt()}))
	if ka == "" {
		t.Fatal("instKey returned empty for a spelled anonymous bind")
	}
	if ka != kb {
		t.Fatalf("copies of one type must share the key:\n%s\n%s", ka, kb)
	}
	// a different type binds a different key.
	sliceOfString := func() *runtime.TypeDef {
		return &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: ast.NewIdent("string")}}
	}
	kc := e.instKey(mkFn(map[string]runtime.Value{"T": sliceOfString()}))
	if kc == ka {
		t.Fatal("[]int and []string binds must key differently")
	}
	// parameter names sort into one encoding regardless of map insertion
	// order.
	k1 := e.instKey(mkFn(map[string]runtime.Value{"V": sliceOfString(), "K": sliceOfInt()}))
	k2 := e.instKey(mkFn(map[string]runtime.Value{"K": sliceOfInt(), "V": sliceOfString()}))
	if k1 == "" || k1 != k2 {
		t.Fatalf("insertion order split the key:\n%s\n%s", k1, k2)
	}
	ki, vi := strings.Index(k1, "|K="), strings.Index(k1, "|V=")
	if ki < 0 || vi < 0 || ki > vi {
		t.Fatalf("binds are not sorted by name: %s", k1)
	}
	// un-internable typedefs key by their own pointer: two placeholders
	// never share a compiled chunk, while one placeholder keys reproducibly.
	un := func() *runtime.TypeDef { return &runtime.TypeDef{Kind: runtime.KindPointer} }
	ku1, ku2 := e.instKey(mkFn(map[string]runtime.Value{"T": un()})), e.instKey(mkFn(map[string]runtime.Value{"T": un()}))
	if ku1 == "" || ku1 == ku2 {
		t.Fatal("un-internable binds must key by pointer")
	}
	u := un()
	ks1, ks2 := e.instKey(mkFn(map[string]runtime.Value{"T": u})), e.instKey(mkFn(map[string]runtime.Value{"T": u}))
	if ks1 != ks2 {
		t.Fatalf("one un-internable typedef changed key:\n%s\n%s", ks1, ks2)
	}
	// a non-typedef bind cannot key an instantiation.
	if k := e.instKey(mkFn(map[string]runtime.Value{"T": int64(1)})); k != "" {
		t.Fatalf("non-typedef bind keyed %q, want \"\"", k)
	}
}

// the intern-widening pins (TODO: intern 表拡張): name-only mints and
// minted pointers over named host types must converge on the bound
// typedef's canonical host:<pkgpath>:<name> key — the same key a bound
// td reaches through splitHostName.
func TestTypeIDHostMintKeysCanonically(t *testing.T) {
	e := NewEngine(".")

	// a bound typedef spells "io/fs.FileMode"; everything else minted for
	// the same type must share its key.
	newMode := func() any { m := fs.FileMode(0); return &m }
	bound := &runtime.TypeDef{Name: "io/fs.FileMode", Kind: runtime.KindNamedBasic, HostNew: newMode}
	want := e.typeIDOf(bound)
	if want != "host:io/fs:FileMode" {
		t.Fatalf("bound typedef keys %q, want host:io/fs:FileMode", want)
	}

	// name-only mint with the reflected identity attached (vm's
	// hostTypedefOf path) keys the same way.
	named := &runtime.TypeDef{Name: "fs.FileMode", HostIdent: reflect.TypeOf(fs.FileMode(0))}
	if diff := cmp.Diff(want, e.typeIDOf(named)); diff != "" {
		t.Errorf("name-only mint key mismatch (-want +got):%s", diff)
	}

	// minted pointer-carrier typedef (vm's hostTypedefOfNew path: HostNew
	// returns *fs.FileMode) keys on the element's package path, not the
	// package-name fragment of td.Name.
	mint := &runtime.TypeDef{Name: "fs.FileMode", Kind: runtime.KindNamedBasic, HostNew: newMode}
	if diff := cmp.Diff(want, e.typeIDOf(mint)); diff != "" {
		t.Errorf("pointer-carrier mint key mismatch (-want +got):%s", diff)
	}
}

// a name-only tag interned before the carrier-bearing mint must not
// stay canonical: the stored descriptor gains the box, or every later
// lookup of the identity loses the host methods.
func TestTypeIDInternUpgradesNameOnlyTag(t *testing.T) {
	e := NewEngine(".")
	newMode := func() any { m := fs.FileMode(0); return &m }

	// the tag hostbridge mints for an interface element's zero —
	// name and HostIdent, deliberately no carrier.
	tag := &runtime.TypeDef{Name: "fs.FileMode", Kind: runtime.KindNamedBasic,
		HostIdent: reflect.TypeOf(fs.FileMode(0))}
	got := e.internTypedef(tag)
	if got.HostNew != nil {
		t.Fatalf("first intern should keep the tag td (no carrier)")
	}

	// the carrier mint arrives later under the same key: canonical is a
	// twin wearing the box, not the bare tag.
	mint := &runtime.TypeDef{Name: "fs.FileMode", Kind: runtime.KindNamedBasic, HostNew: newMode}
	canon := e.internTypedef(mint)
	if canon.HostNew == nil {
		t.Fatalf("canonical typedef lost the carrier: %+v", canon)
	}
	if diff := cmp.Diff("fs.FileMode", canon.Name); diff != "" {
		t.Errorf("canonical name mismatch (-want +got):%s", diff)
	}
	// and a third lookup returns the upgraded descriptor.
	tag2 := &runtime.TypeDef{Name: "fs.FileMode", Kind: runtime.KindNamedBasic,
		HostIdent: reflect.TypeOf(fs.FileMode(0))}
	if e.internTypedef(tag2) != canon {
		t.Errorf("re-intern did not return the upgraded canonical")
	}
}
