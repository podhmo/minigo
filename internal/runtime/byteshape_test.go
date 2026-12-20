package runtime

import (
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
