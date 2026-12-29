package compile

import (
	"go/constant"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// TestFuseKeepsTheRest checks that fuse changes only the first instruction
// of a sequence, so that a jump into the middle and the position of an
// error keep working.
func TestFuseKeepsTheRest(t *testing.T) {
	small := &runtime.UConst{V: constant.MakeInt64(7)}
	large := &runtime.UConst{V: constant.MakeInt64(1 << 40)}
	ops := []bytecode.Op{
		bytecode.OpLocal, bytecode.OpConst, bytecode.OpBinary, bytecode.OpJumpFalse,
		bytecode.OpLocal, bytecode.OpLocal, bytecode.OpLocal, bytecode.OpBinary,
		bytecode.OpConst, bytecode.OpBinary,
		bytecode.OpGlobal, bytecode.OpLocalType, bytecode.OpCoerceTop,
		bytecode.OpGlobal, bytecode.OpLocalType, bytecode.OpAssert,
	}
	ch := &bytecode.Chunk{Consts: []any{small, large}}
	for _, op := range ops {
		ch.Code = append(ch.Code, bytecode.Instruction{Op: op, C: -1, Pos: 1})
	}
	ch.Code[8].A = 1
	want := append([]bytecode.Instruction{}, ch.Code...)
	want[0].Op, want[0].B, want[0].C = bytecode.OpLocalConstBinary, 1, 7
	want[5].Op = bytecode.OpLocalLocalBinary
	want[8].Op = bytecode.OpConstBinary // the constant does not fit in C
	want[10].Op = bytecode.OpGlobalCoerce

	fuse(ch)
	if diff := cmp.Diff(want, ch.Code); diff != "" {
		t.Errorf("fuse mismatch (-want +got):\n%s", diff)
	}
	for i, ins := range ch.Code {
		if got := ins.Op.Unfused(); got != ops[i] {
			t.Errorf("instruction %d: Unfused() = %s, want %s", i, got, ops[i])
		}
	}
}
