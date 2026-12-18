package runtime

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestOpaqueKeyTypedNilPointerIdentity(t *testing.T) {
	pointer := typeExpr(t, "*T")
	left := &TypeDef{Kind: KindPointer, Anon: pointer, Pkg: &Package{Path: "example.com/left"}}
	right := &TypeDef{Kind: KindPointer, Anon: pointer, Pkg: &Package{Path: "example.com/right"}}

	// Interleave stores into independent host containers and then load
	// from the first. Textually identical *T spellings must not share
	// an entry in the process-wide restoration table.
	leftKey := OpaqueKey(&TypedNil{Typ: left})
	rightKey := OpaqueKey(&TypedNil{Typ: right})
	if leftKey == rightKey {
		t.Error("nil pointers to types from distinct packages share a host key")
	}
	got, ok := OpaqueKeyOrig(leftKey)
	nilPtr, isTypedNil := got.(*TypedNil)
	if !ok || !isTypedNil {
		t.Fatalf("restoring the first key returned %T, ok=%t", got, ok)
	}
	if diff := cmp.Diff(left.Pkg.Path, nilPtr.Typ.Pkg.Path); diff != "" {
		t.Errorf("restored pointer type's package (-want +got):\n%s", diff)
	}
}
