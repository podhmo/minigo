package vm

import (
	"fmt"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/runtime"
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
	if tagIsNamed(td) {
		return runtime.Tag(td, x), true
	}
	return x, true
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

// convertMap implements `M(x)` on map typedefs: identical underlying
// shapes share the same map (key types are part of the shape). The Named
// wrap keeps the declared tag while sends/indexes resolve through to the
// shared underlying map — Go's conversion aliases the map.
func (v *VM) convertMap(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	m, ok := x.(*runtime.Map)
	var cur *runtime.TypeDef
	if m != nil {
		cur = m.Typ
	}
	return v.convertShared(td, x, cur, ok)
}

// convertChan implements `C(x)` on channel typedefs: identical underlying
// shapes share the same channel. The Named wrap keeps the declared tag
// while the underlying queue stays shared — Go's conversion aliases the
// channel.
func (v *VM) convertChan(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	ch, ok := x.(*runtime.Chan)
	var cur *runtime.TypeDef
	if ch != nil {
		cur = ch.Typ
	}
	return v.convertShared(td, x, cur, ok)
}
