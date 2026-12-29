package integrationtest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestStringIndexByteIdentity pins the externally visible type of s[i]:
// byte and uint8 are one predeclared type, so the shared byte value used
// by the VM must be assignable, assertable, formatted, and reflected the
// same way as before.
func TestStringIndexByteIdentity(t *testing.T) {
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want any
	}{
		{"AssignBothSpellings", int64(219)},
		{"AssertBothSpellings", int64(1)},
		{"TypeSwitchByte", int64(97)},
		{"TypeSwitchUint8", int64(97)},
		{"FormatByte", "uint8/97"},
		{"ReflectByte", "uint8/uint8/true"},
		{"IndependentSharedReads", int64(195)},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			got := run(t, e, "../testdata/stringindex", tc.fn)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s() mismatch (-want +got):\n%s", tc.fn, diff)
			}
		})
	}
}
