package integrationtest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestByteAppendShapes pins the sharing, growth, spread, nil, and named
// slice behavior of the compact byte append fast path.
func TestByteAppendShapes(t *testing.T) {
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want any
	}{
		{"MultiOrder", "abc"},
		{"SpreadOrder", "abc"},
		{"NilAppend", "x"},
		{"WithinCapacityAliases", "2/zbc"},
		{"GrowthDoesNotAlias", "2/abc"},
		{"NamedSliceAppend", "ab/2"},
		{"OverlappingSpread", "aabc"},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			got := run(t, e, "../testdata/byteappend", tc.fn)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s() mismatch (-want +got):\n%s", tc.fn, diff)
			}
		})
	}
}
