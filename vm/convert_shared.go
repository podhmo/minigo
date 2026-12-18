package vm

import (
	"fmt"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// convertHostFunc converts a boxed host function when its reflected
// signature matches the target's underlying signature. Bound func results
// (context.CancelFunc) ride GoValue boxes, unlike script function values.
func (v *VM) convertHostFunc(td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool) {
	gv, ok := x.(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	rt := hostbridge.TypeOf(gv.V)
	if rt == nil || rt.Kind() != hostbridge.KindFunc {
		return nil, false
	}
	matches := td.Name != "" && rt.String() == runtime.DisplayName(td)
	if !matches {
		if sig := v.reflectFuncTypedef(rt); sig != nil {
			ut := v.peelNamed(td)
			if ut == nil {
				ut = td
			}
			matches = v.sigTypEq(ut, sig)
		}
	}
	if !matches {
		return nil, false
	}
	return runtime.Tag(td, x), true
}

// convertShared shares the container a map/chan typedef conversion
// aliases: cur is the value's declared shape when one is known.
func (v *VM) convertShared(td *runtime.TypeDef, x runtime.Value, cur *runtime.TypeDef, ok bool) (runtime.Value, error) {
	if !ok {
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
	}
	if cur != nil && !v.convShapeEq(cur, td) {
		return nil, fmt.Errorf("cannot convert %s to %s", tdName(cur), tdName(td))
	}
	return runtime.Tag(td, x), nil
}

// convertContainer implements map and chan typedef conversions: identical
// underlying shapes share the same backing (keys are part of a map's
// shape). The Named wrap keeps the declared tag while operations resolve
// through to the shared container — Go's conversion aliases both.
func (v *VM) convertContainer(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	var cur *runtime.TypeDef
	ok := false
	switch td.Kind {
	case runtime.KindMap:
		if c, isMap := x.(*runtime.Map); isMap {
			cur, ok = c.Typ, true
		}
	case runtime.KindChan:
		if c, isChan := x.(*runtime.Chan); isChan {
			cur, ok = c.Typ, true
		}
	}
	return v.convertShared(td, x, cur, ok)
}
