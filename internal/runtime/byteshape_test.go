package runtime

import (
	"go/ast"
	stdruntime "runtime"
	"testing"
	"weak"
)

type cloneBytesBacking struct{ bytes [1024]byte }

func cloneEmptyBacking() (weak.Pointer[cloneBytesBacking], []byte) {
	backing := new(cloneBytesBacking)
	empty := backing.bytes[:0]
	return weak.Make(backing), CloneBytes(empty)
}

func TestCloneBytesNilEmptyAndBacking(t *testing.T) {
	if got := CloneBytes(nil); got != nil {
		t.Fatalf("CloneBytes(nil) is non-nil: %#v", got)
	}
	if got := CloneBytes([]byte{}); got == nil {
		t.Fatal("CloneBytes([]byte{}) is nil")
	}
	if got := CloneBytes(make([]byte, 3, 8)); cap(got) != len(got) {
		t.Fatalf("CloneBytes cap = %d, want len %d", cap(got), len(got))
	}

	weakBacking, clone := cloneEmptyBacking()
	if clone == nil {
		t.Fatal("CloneBytes(empty non-nil) is nil")
	}
	stdruntime.GC()
	stdruntime.GC()
	if weakBacking.Value() != nil {
		t.Fatal("CloneBytes(empty non-nil) retained the source backing array")
	}
}

func TestByteTypRejectsShadowedDeclarations(t *testing.T) {
	if !ByteTyp(BasicTypedef("byte")) {
		t.Fatal("predeclared byte is not a byte type")
	}
	for _, td := range []*TypeDef{
		{Name: "byte", Kind: KindNamedBasic, Spec: &ast.TypeSpec{}},
		{Name: "byte", Kind: KindNamedBasic, Pkg: &Package{}},
		{Name: "byte", Kind: KindNamedBasic, Local: true},
	} {
		if ByteTyp(td) {
			t.Fatalf("shadowed byte declaration %v is a predeclared byte type", td)
		}
	}
}
