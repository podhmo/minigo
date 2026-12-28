package integrationtest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestByteShadowAppendShiftWidth(t *testing.T) {
	e := newEngine(t)
	got := run(t, e, "../testdata/byteshadow", "AppendShiftWidth", int64(15))
	if diff := cmp.Diff(int64(128), got); diff != "" {
		t.Errorf("AppendShiftWidth() mismatch (-want +got):\n%s", diff)
	}
}
