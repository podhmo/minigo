package stdreflect

import (
	"go/ast"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func compactByteSlices16KiB() (a, b *runtime.Slice) {
	td := &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: ast.NewIdent("byte")}}
	ab := make([]byte, 16*1024)
	bb := make([]byte, 16*1024)
	for i := range ab {
		ab[i] = byte(i)
		bb[i] = byte(i)
	}
	return runtime.NewByteSlice(ab, td), runtime.NewByteSlice(bb, td)
}

func TestDeepEqualCompactBytesAllocation(t *testing.T) {
	a, b := compactByteSlices16KiB()
	equal := false
	allocs := testing.AllocsPerRun(10, func() {
		equal = deepEql(a, b, nil)
	})
	if !equal {
		t.Fatal("deepEql returned false for equal compact byte slices")
	}
	if allocs > 4 {
		t.Fatalf("deepEql used %v allocations per run, want at most 4", allocs)
	}
}

func TestDeepEqualVirtualSlices(t *testing.T) {
	td := &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: &ast.StructType{Fields: &ast.FieldList{}}}}
	const n = 1 << 22
	a := &runtime.Slice{N: n, CapN: n, Typ: td}
	b := &runtime.Slice{N: n, CapN: n, Typ: td}
	if !deepEql(a, b, nil) {
		t.Fatal("deepEql returned false for equal virtual slices")
	}
}

func BenchmarkDeepEqualCompactBytes16KiB(b *testing.B) {
	x, y := compactByteSlices16KiB()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if !deepEql(x, y, nil) {
			b.Fatal("deepEql returned false for equal compact byte slices")
		}
	}
}
