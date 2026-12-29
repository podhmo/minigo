package integrationtest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestFrameCellIdentity pins cell aliasing and renewal while frame cell
// blocks are reused by chunk shape and publishing slots move to the heap.
func TestFrameCellIdentity(t *testing.T) {
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want any
	}{
		{"RefSeesLaterWrites", int64(3)},
		{"RefsAlias", int64(4)},
		{"LoopRebindKeepsPublishedCell", int64(0)},
		{"LoopRebindKeepsCapturedCell", int64(0)},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			got := run(t, e, "../testdata/framecells", tc.fn)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s() mismatch (-want +got):\n%s", tc.fn, diff)
			}
		})
	}
}
