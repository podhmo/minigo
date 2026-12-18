package vm

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/runtime"
)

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
