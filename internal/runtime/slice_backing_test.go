package runtime

import (
	"testing"
	"unsafe"
)

func TestSliceHeaderStaysIn96ByteClass(t *testing.T) {
	if got := unsafe.Sizeof(Slice{}); got > 96 {
		t.Fatalf("unsafe.Sizeof(Slice{}) = %d, want at most 96", got)
	}
}

func TestSliceBackingNilEmptyAndCap(t *testing.T) {
	if got := NewSlice(nil, nil).Elems(); got != nil {
		t.Fatalf("NewSlice(nil).Elems() is non-nil: %#v", got)
	}
	if got := NewSlice([]Value{}, nil).Elems(); got == nil {
		t.Fatal("NewSlice(empty).Elems() is nil")
	}
	if got := NewSlice(make([]Value, 1, 8), nil).Elems(); len(got) != 1 || cap(got) != 8 {
		t.Fatalf("value backing len/cap = %d/%d, want 1/8", len(got), cap(got))
	}

	if got, ok := NewByteSlice(nil, nil).Bytes(); !ok || got != nil {
		t.Fatalf("NewByteSlice(nil).Bytes() = %#v, %v; want nil, true", got, ok)
	}
	if got, ok := NewByteSlice([]byte{}, nil).Bytes(); !ok || got == nil {
		t.Fatalf("NewByteSlice(empty).Bytes() = %#v, %v; want non-nil, true", got, ok)
	}
	if got, ok := NewByteSlice(make([]byte, 1, 8), nil).Bytes(); !ok || len(got) != 1 || cap(got) != 8 {
		t.Fatalf("byte backing len/cap = %d/%d, want 1/8", len(got), cap(got))
	}
}

func TestVirtualSliceBacking(t *testing.T) {
	v := NewVirtualSlice(3, 8, "z", nil)
	if !v.Virtual() {
		t.Fatal("NewVirtualSlice is not virtual")
	}
	if v.Len() != 3 || v.Cap() != 8 {
		t.Fatalf("virtual len/cap = %d/%d, want 3/8", v.Len(), v.Cap())
	}
	if got := v.Elem(1); got != "z" {
		t.Fatalf("virtual elem = %#v, want z", got)
	}
	if len(v.Elems()) != 0 {
		t.Fatalf("virtual Elems length = %d, want 0", len(v.Elems()))
	}

	sub := v.Reslice(1, 2, 8, nil, false)
	if !sub.Virtual() || sub.Len() != 1 || sub.Cap() != 7 {
		t.Fatalf("virtual reslice virtual/len/cap = %v/%d/%d, want true/1/7", sub.Virtual(), sub.Len(), sub.Cap())
	}
	empty := v.Reslice(0, 0, 0, nil, true)
	if empty.Virtual() || empty.Len() != 0 || empty.Cap() != 0 {
		t.Fatalf("zero-extent reslice virtual/len/cap = %v/%d/%d, want false/0/0", empty.Virtual(), empty.Len(), empty.Cap())
	}
}
