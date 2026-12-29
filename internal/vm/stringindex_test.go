package vm

import (
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func stringIndexTestVM() *VM {
	return &VM{H: Hooks{Builtin: func(name string) (runtime.Value, bool) {
		td := runtime.BasicTypedef(name)
		return td, td != nil
	}}}
}

func TestIndexStringUsesSharedByteValue(t *testing.T) {
	v := stringIndexTestVM()
	got := v.index(nil, "abc", int64(1))
	if got != runtime.ByteValue('b') {
		t.Fatalf("string index did not return the shared byte value: %#v", got)
	}
}

var stringIndexSink runtime.Value

func BenchmarkIndexStringByte(b *testing.B) {
	v := stringIndexTestVM()
	s := "abcdefghijklmnopqrstuvwxyz"
	idx := int64(3)
	b.ReportAllocs()
	for b.Loop() {
		stringIndexSink = v.index(nil, s, idx)
	}
}
