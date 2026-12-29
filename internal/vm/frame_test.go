package vm

import (
	"testing"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

func TestLocalCellPublicationIsLearned(t *testing.T) {
	ch := &bytecode.Chunk{NLocals: 1}
	f := &frame{
		ch:           ch,
		cells:        make([]runtime.Cell, 1),
		slotRefs:     make([]localCell, 1),
		locals:       make([]runtime.Value, 1),
		cellsAligned: true,
	}
	f.slotRefs[0].c = &f.cells[0]
	f.locals[0] = &f.slotRefs[0]

	f.localCell(0)
	if got := ch.PublishedSlots.Load(); got&1 == 0 {
		t.Fatalf("published slot bit was not learned: %b", got)
	}
	if !f.cellsLeaked {
		t.Fatal("first publication did not retire the pooled block")
	}
}

func TestLocalCellPublicationSlot64Boundary(t *testing.T) {
	newFrame := func(n int) (*frame, *bytecode.Chunk) {
		ch := &bytecode.Chunk{NLocals: n}
		f := &frame{
			ch:           ch,
			cells:        make([]runtime.Cell, n),
			slotRefs:     make([]localCell, n),
			locals:       make([]runtime.Value, n),
			ltyps:        make([]*runtime.TypeDef, n),
			cellsAligned: true,
		}
		for i := 0; i < n; i++ {
			f.cells[i].Elem = runtime.NIL
			f.slotRefs[i].c = &f.cells[i]
			f.locals[i] = &f.slotRefs[i]
		}
		return f, ch
	}

	t.Run("slot 63 learns its own bit", func(t *testing.T) {
		f, ch := newFrame(64)
		f.localCell(63)
		want := uint64(1) << 63
		if got := ch.PublishedSlots.Load(); got != want {
			t.Fatalf("PublishedSlots = %b, want bit 63", got)
		}
		if f.publishedLocalHigh {
			t.Fatal("slot 63 used the shared high publication flag")
		}
	})

	t.Run("slot 64 shares high publication with slot 65", func(t *testing.T) {
		f, ch := newFrame(66)
		old64, _ := f.boxedCell(64)
		old65, _ := f.boxedCell(65)
		old64.Elem = int64(64)
		old65.Elem = int64(65)

		if got := f.localCell(64); got != old64 {
			t.Fatalf("localCell(64) = %p, want the original cell %p", got, old64)
		}
		if got := ch.PublishedSlots.Load(); got != 0 {
			t.Fatalf("slot 64 was learned into PublishedSlots: %b", got)
		}
		if !f.publishedLocalHigh {
			t.Fatal("slot 64 did not use the shared high publication flag")
		}

		f.rebindLocalCell(64, old64, int64(164))
		f.rebindLocalCell(65, old65, int64(165))
		if old64.Elem != int64(64) {
			t.Fatalf("published slot 64 old cell = %#v, want 64", old64.Elem)
		}
		if old65.Elem != int64(65) {
			t.Fatalf("unpublished sibling slot 65 old cell = %#v, want 65", old65.Elem)
		}
		new64, _ := f.boxedCell(64)
		new65, _ := f.boxedCell(65)
		if new64 == old64 || new65 == old65 {
			t.Fatal("rebinding a high-published slot reused its old cell")
		}
		if new64.Elem != int64(164) || new65.Elem != int64(165) {
			t.Fatalf("rebound values = %#v/%#v, want 164/165", new64.Elem, new65.Elem)
		}
	})
}
