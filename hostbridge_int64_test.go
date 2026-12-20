package minigo

import (
	"go/constant"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

func TestInt64OfReplaysNonconstantShiftOps(t *testing.T) {
	in := &runtime.UConst{
		V:    constant.MakeInt64(8),
		Wrap: true,
		WrapOps: []runtime.WrapOp{
			{Op: bytecode.BinQuo, Arg: constant.MakeInt64(2)},
		},
	}
	if diff := cmp.Diff(int64(4), hostbridge.Int64Of(in)); diff != "" {
		t.Fatalf("Int64Of mismatch (-want +got):\n%s", diff)
	}
}
