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

func TestByteShadowNetIPShares(t *testing.T) {
	e := newEngine(t)
	got := run(t, e, "../testdata/byteshadow", "NetIPShares")
	if diff := cmp.Diff("9.2.3.4", got); diff != "" {
		t.Errorf("NetIPShares() mismatch (-want +got):\n%s", diff)
	}
}

func TestByteShadowPointerAlias(t *testing.T) {
	e := newEngine(t)
	got := run(t, e, "../testdata/byteshadow", "PointerAlias")
	if diff := cmp.Diff(int64(7), got); diff != "" {
		t.Errorf("PointerAlias() mismatch (-want +got):\n%s", diff)
	}
}
