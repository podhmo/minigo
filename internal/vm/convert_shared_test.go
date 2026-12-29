package vm

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/runtime"
)

func TestConvertByteUsesSharedValue(t *testing.T) {
	v := &VM{}
	for _, name := range []string{"byte", "uint8"} {
		got, err := v.convert(runtime.BasicTypedef(name), int64(300))
		if err != nil {
			t.Fatalf("convert(%s, 300): %v", name, err)
		}
		if want := runtime.ByteValue(44); got != want {
			t.Errorf("convert(%s, 300) = %#v, want shared byte value %#v", name, got, want)
		}
		got, err = v.convert(runtime.BasicTypedef(name), -1.0)
		if err != nil {
			t.Fatalf("convert(%s, -1.0): %v", name, err)
		}
		if want := runtime.ByteValue(255); got != want {
			t.Errorf("convert(%s, -1.0) = %#v, want shared byte value %#v", name, got, want)
		}
	}
}

func TestConvertContainerRejectsMismatchedUntaggedContainer(t *testing.T) {
	v := &VM{}
	cases := []struct {
		name string
		td   *runtime.TypeDef
		x    runtime.Value
	}{
		{name: "map to chan", td: &runtime.TypeDef{Kind: runtime.KindChan}, x: runtime.NewMap(nil, false)},
		{name: "chan to map", td: &runtime.TypeDef{Kind: runtime.KindMap}, x: &runtime.Chan{C: make(chan runtime.Value)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := v.convertContainer(tc.td, tc.x)
			if diff := cmp.Diff(true, err != nil); diff != "" {
				t.Errorf("conversion error presence mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
