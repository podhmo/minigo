package minigo

import (
	"go/ast"
	"go/token"
	"testing"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/syntax"
)

// Use a real declaration index and a promoted field, with the embed already
// resolved so the measurement excludes package loading and compilation.
func promotedFieldFixture(t testing.TB) (*Engine, *runtime.Struct, *source.IndexSource) {
	t.Helper()
	file, err := syntax.ParseFile(token.NewFileSet(), "p.go", []byte("package p; type E struct{ X int }; type S struct{ E }"))
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Build([]*syntax.File{file})
	if err != nil {
		t.Fatal(err)
	}
	src := &source.IndexSource{IndexedFunc: func(string) *index.Index { return ix }}
	e := NewEngine(".")
	e.fieldPaths = source.NewFieldPaths(src)
	pkg := &runtime.Package{Path: "p"}
	def := func(i int, field string) *runtime.TypeDef {
		spec := file.AST.Decls[i].(*ast.GenDecl).Specs[0].(*ast.TypeSpec)
		return &runtime.TypeDef{Name: spec.Name.Name, Kind: runtime.KindStruct, Pkg: pkg, Spec: spec, File: file, Fields: []string{field}}
	}
	inner := &runtime.Struct{Def: def(0, "X"), Fields: []runtime.Value{int64(7)}}
	outer := def(1, "E")
	outer.EmbedIdx = []int{0}
	outer.EmbedSpecs = []ast.Expr{ast.NewIdent("E")}
	return e, &runtime.Struct{Def: outer, Fields: []runtime.Value{inner}}, src
}

func promotedFieldChunk(s *runtime.Struct, ins bytecode.Instruction) *bytecode.Chunk {
	return &bytecode.Chunk{
		Consts: []any{s, "X"},
		Sites:  []*bytecode.GlobalSite{{}},
		Code:   []bytecode.Instruction{{Op: bytecode.OpConst}, ins, {Op: bytecode.OpReturn, A: 1}},
	}
}

func BenchmarkDeclaredFieldPath(b *testing.B) {
	e, s, src := promotedFieldFixture(b)
	// The first lookup includes a fresh field-path service, but reuses
	// the declaration index.
	for _, mode := range []string{"first", "hit", "clone", "pointerClone"} {
		b.Run(mode, func(b *testing.B) {
			td := s.Def
			if mode == "pointerClone" {
				td = &runtime.TypeDef{Kind: runtime.KindPointer, File: td.File, Pkg: td.Pkg, Anon: &ast.StarExpr{X: ast.NewIdent("S")}}
			}
			if mode != "first" {
				if _, found, _ := e.fieldPath(td, "X"); !found {
					b.Fatal("missing X")
				}
			}
			if mode == "clone" || mode == "pointerClone" {
				// Exclude cloning itself: this measures lookup on a non-canonical descriptor.
				td = runtime.CloneUncached(td)
			}
			b.ReportAllocs()
			for b.Loop() {
				if mode == "first" {
					e.fieldPaths = source.NewFieldPaths(src)
				}
				if _, found, decided := e.fieldPath(td, "X"); !found || !decided {
					b.Fatal("missing X")
				}
			}
		})
	}
	// Reset just the instruction site to model different sites resolving
	// the same name. Both modes include the cost of calling the VM.
	v := e.newVM()
	v.H.ResolveType = func(*runtime.TypeDef, ast.Expr) (*runtime.TypeDef, error) {
		return s.Fields[0].(*runtime.Struct).Def, nil
	}
	v.H.FieldTypes = nil
	v.H.TypeMethodInfoOf = nil
	for _, ins := range []bytecode.Instruction{{Op: bytecode.OpSelect, A: 1}, {Op: bytecode.OpFieldRef, A: 1, B: 1}} {
		for _, mode := range []string{"freshSite", "sameSite"} {
			b.Run(ins.Op.String()+"/"+mode, func(b *testing.B) {
				ch := promotedFieldChunk(s, ins)
				fn := &runtime.Function{Pkg: s.Def.Pkg, Chunk: ch}
				if _, err := v.Call(fn, nil); err != nil || ch.Sites[0].Cache.Load() == nil {
					b.Fatalf("site not populated: %v", err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if mode == "freshSite" {
						ch.Sites[0] = &bytecode.GlobalSite{}
					}
					if _, err := v.Call(fn, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestDeclaredFieldPathFallback(t *testing.T) {
	e, s, _ := promotedFieldFixture(t)
	v := e.newVM()
	v.H.ResolveType = func(*runtime.TypeDef, ast.Expr) (*runtime.TypeDef, error) {
		return s.Fields[0].(*runtime.Struct).Def, nil
	}
	v.H.TypeMethodInfoOf = nil
	v.H.FieldTypes = nil
	// Without a declaration the engine defers, but the embedded value
	// still carries the field. Retry the same sites once the index can answer.
	declared := s.Def
	s.Def = runtime.CloneUncached(declared)
	s.Def.Spec = nil
	selectX := promotedFieldChunk(s, bytecode.Instruction{Op: bytecode.OpSelect, A: 1})
	refX := promotedFieldChunk(s, bytecode.Instruction{Op: bytecode.OpFieldRef, A: 1, B: 1})
	call := func(ch *bytecode.Chunk) runtime.Value {
		t.Helper()
		x, err := v.Call(&runtime.Function{Pkg: s.Def.Pkg, Chunk: ch}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	ref := call(refX).(*runtime.FieldRef)
	if ref.Path.Len() != 0 || !ref.Set(int64(11)) {
		t.Fatal("expected a writable name-based reference")
	}
	if got := call(selectX); got != int64(11) {
		t.Fatalf("fallback read = %v", got)
	}
	for _, ch := range []*bytecode.Chunk{selectX, refX} {
		if ch.Sites[0].Cache.Load() != nil {
			t.Fatal("deferred path populated a site")
		}
	}
	s.Def = declared
	ref = call(refX).(*runtime.FieldRef)
	if ref.Path.Len() != 2 || !ref.Set(int64(13)) {
		t.Fatal("expected a writable declared path")
	}
	if got := call(selectX); got != int64(13) || selectX.Sites[0].Cache.Load() == nil {
		t.Fatalf("declared read = %v, expected a cached 13", got)
	}
}

func TestFieldPathClone(t *testing.T) {
	e, s, src := promotedFieldFixture(t)
	if _, found, _ := e.fieldPath(s.Def, "X"); !found {
		t.Fatal("missing X")
	}
	clone := runtime.CloneUncached(s.Def)
	src.IndexedFunc = func(string) *index.Index { t.Fatal("clone re-explored the declaration"); return nil }
	if n := testing.AllocsPerRun(100, func() {
		path, found, _ := e.fieldPath(clone, "X")
		if !found || path.Len() != 2 || path.At(0) != 0 || path.At(1) != 0 {
			t.Fatal("wrong cloned path")
		}
	}); n != 0 {
		t.Fatalf("clone lookup allocated %g times", n)
	}
}

func TestFieldPathID(t *testing.T) {
	e := NewEngine(".")
	pkg := &runtime.Package{Path: "p"}
	file := &syntax.File{}
	decl := func() *runtime.TypeDef { return srcTd(pkg, file, 10, "S") }
	base := e.fieldPathID(decl())
	if base.File != file || e.fieldPathID(decl()) != base {
		t.Fatal("same declaration should share its source key")
	}
	for _, other := range []*runtime.TypeDef{
		srcTd(pkg, &syntax.File{}, 10, "S"),
		srcTd(pkg, file, 20, "T"),
		srcTd(&runtime.Package{Path: "q"}, file, 10, "S"),
	} {
		if e.fieldPathID(other) == base {
			t.Fatal("different source declarations shared a field key")
		}
	}
	for _, outer := range []bool{false, true} {
		key := func(name string) source.FieldPathID {
			td := decl()
			arg := runtime.BasicTypedef(name)
			if outer {
				td.OuterArgs = []runtime.Value{arg}
			} else {
				// A transient copy can retain Binds after dropping TParams.
				td.Binds = map[string]runtime.Value{"T": arg}
			}
			return e.fieldPathID(td)
		}
		a, b := key("int"), key("string")
		if a == b || a == base || a.ID == "" || b.ID == "" {
			t.Fatalf("type arguments lost (outer=%v): %v, %v", outer, a, b)
		}
	}
}

func TestPointerFieldPathID(t *testing.T) {
	e, s, src := promotedFieldFixture(t)
	src.LoadFunc = func(path string) (*index.Index, error) { t.Fatalf("key construction loaded %s", path); return nil, nil }
	base := e.fieldPathID(s.Def)
	ptr := &runtime.TypeDef{Kind: runtime.KindPointer, Pkg: s.Def.Pkg, File: s.Def.File, Anon: &ast.StarExpr{X: ast.NewIdent("S")}}
	imported := runtime.CloneUncached(ptr)
	imported.Pkg = &runtime.Package{Path: "other"}
	imported.File = &syntax.File{Imports: []*syntax.Import{{Alias: "lib", Path: "p"}}}
	imported.Anon = &ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("lib"), Sel: ast.NewIdent("S")}}
	for _, td := range []*runtime.TypeDef{ptr, imported} {
		if key := e.fieldPathID(td); key != base {
			t.Fatalf("pointer key %v differs from declaration %v", key, base)
		}
		path, found, _ := e.fieldPath(td, "X")
		if !found || path.Len() != 2 {
			t.Fatal("missing promoted field through pointer")
		}
	}
	// No package loading on a missing index, and no stale path reused
	// when the same package is parsed again at the same positions.
	src.IndexedFunc = func(string) *index.Index { return nil }
	if key := e.fieldPathID(ptr); key.File != nil {
		t.Fatal("missing index yielded a declaration key")
	}
	_, next, newSrc := promotedFieldFixture(t)
	src.IndexedFunc = newSrc.IndexedFunc
	if key := e.fieldPathID(ptr); key == base || key.File != next.Def.File {
		t.Fatal("pointer did not follow the new declaration")
	}
}
