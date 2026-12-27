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
	// the declaration index and the engine's TypeID.
	for _, mode := range []string{"first", "hit"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if mode == "first" {
					e.fieldPaths = source.NewFieldPaths(src)
				}
				if _, found, decided := e.fieldPath(s.Def, "X"); !found || !decided {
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
