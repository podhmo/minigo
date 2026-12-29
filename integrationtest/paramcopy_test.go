package integrationtest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestParamCopyValueSemantics pins the assignment copies that remain
// required while redundant binder/prologue copies are elided.
func TestParamCopyValueSemantics(t *testing.T) {
	e := newEngine(t)
	for _, fn := range []string{
		"ParamArrayDoesNotAlias",
		"DirectReceiverDoesNotAlias",
		"MethodValueReceiverDoesNotAlias",
		"ParamArraySliceCopyDepth",
	} {
		t.Run(fn, func(t *testing.T) {
			got := run(t, e, "../testdata/paramcopy", fn)
			if diff := cmp.Diff(int64(1), got); diff != "" {
				t.Errorf("%s() mismatch (-want +got):\n%s", fn, diff)
			}
		})
	}
}
