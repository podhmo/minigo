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
