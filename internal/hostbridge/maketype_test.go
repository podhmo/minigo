package hostbridge

import (
	"go/constant"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/runtime"
)

func TestInt64OfKeepsInt64Width(t *testing.T) {
	const maxInt64 = int64(9223372036854775807)
	tests := []struct {
		name string
		in   any
		want int64
	}{
		{name: "int64 max", in: maxInt64, want: maxInt64},
		{name: "untyped integer constant", in: &runtime.UConst{V: constant.MakeInt64(maxInt64)}, want: maxInt64},
		{name: "integer-valued exponent constant", in: &runtime.UConst{V: constant.MakeFloat64(1e6)}, want: int64(1e6)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, Int64Of(tc.in)); diff != "" {
				t.Fatalf("Int64Of mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
