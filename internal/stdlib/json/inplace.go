package stdjson

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// jsonMaxPointerHops bounds the descent through pointers held by
// interfaces: a self-referencing one (a = &a) must error, not exhaust the
// stack.
const jsonMaxPointerHops = 64

// jsonPriorStruct returns the struct prior holds when it is one of type
// td. A named delegate (`type B A`) shapes through a copied typedef, so
// identity alone would miss it; prior sits in a slot declared as td, and
// matching fields settle the rest.
func jsonPriorStruct(prior runtime.Value, td *runtime.TypeDef) (*runtime.Struct, bool) {
	s, ok := runtime.Unwrap(prior).(*runtime.Struct)
	if !ok || s.Def == nil {
		return nil, false
	}
	return s, s.Def == td || slices.Equal(s.Def.Fields, td.Fields)
}

// jsonSameStorage reports whether v is the very struct or array prior
// holds: it was decoded in place, and storing it again would replace the
// storage other pointers reach with a copy.
func jsonSameStorage(v, prior runtime.Value) bool {
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.Struct:
		return runtime.Unwrap(prior) == runtime.Value(x)
	case *runtime.Slice:
		return runtime.Unwrap(prior) == runtime.Value(x)
	}
	return false
}

// jsonShapeElem shapes element i of a JSON array.
func jsonShapeElem(c runtime.VMCaller, arr []*jsonDom, i int, et *runtime.TypeDef, prior runtime.Value, ectx *jsonErrCtx) runtime.Value {
	ectx.push(strconv.Itoa(i), arr[i])
	defer ectx.pop()
	return jsonShape(c, arr[i], et, prior, ectx)
}

// jsonShapeSlice decodes a JSON array into a slice the way gc does: the
// existing backing array is reused up to its capacity, each element
// merging into what the array holds there (past the old length too), and
// only a longer input moves to a grown array.
func jsonShapeSlice(c runtime.VMCaller, arr []*jsonDom, td, et *runtime.TypeDef, prior runtime.Value, ectx *jsonErrCtx) runtime.Value {
	n := int64(len(arr))
	if n == 0 {
		// empty, not nil, and never the old array.
		return runtime.PackElems([]runtime.Value{}, td)
	}
	var full *runtime.Slice
	if ps, ok := runtime.Unwrap(prior).(*runtime.Slice); ok && !ps.Virtual() && ps.Cap() > 0 {
		full = ps.Reslice(0, ps.Cap(), ps.Cap(), td, true)
		for i := range min(n, full.Len()) {
			full.SetElem(i, jsonShapeElem(c, arr, int(i), et, full.Elem(i), ectx))
		}
		if n <= full.Len() {
			return full.Reslice(0, n, full.Len(), td, true)
		}
	}
	var kept []runtime.Value
	if full != nil {
		kept = full.Elems()
	}
	el := make([]runtime.Value, n, jsonGrownCap(c, td, len(kept), len(arr)))
	for i, e := range kept {
		// the grown array holds copies, like growslice's memmove.
		el[i] = runtime.Copy(e)
	}
	for i := len(kept); i < len(arr); i++ {
		el[i] = jsonShapeElem(c, arr, i, et, nil, ectx)
	}
	spare := el[n:cap(el)]
	for i := range spare {
		spare[i] = c.ElemZero(td)
	}
	return runtime.PackElems(el[:cap(el)], td).Reslice(0, n, int64(cap(el)), td, true)
}

// jsonGrownCap is the capacity gc reaches appending elements one at a
// time to a full array of oldCap until n fit.
func jsonGrownCap(c runtime.VMCaller, td *runtime.TypeDef, oldCap, n int) int {
	ec, ok := c.(runtime.ElemTyper)
	if !ok {
		return n
	}
	et, err := ec.ElemOf(td)
	if err != nil || et == nil {
		return n
	}
	h := minireflect.CallerHooks(c)
	size := minireflect.SizeOf(h, et)
	if size == 0 {
		return n
	}
	noscan := !minireflect.HasPointers(h, et)
	for oldCap < n {
		oldCap = runtime.GrowSliceCap(oldCap+1, oldCap, oldCap, size, noscan, true)
	}
	return oldCap
}

// jsonPtrPtrElem returns *T when v is a **T, else nil. The declared type
// decides, so an inner pointer that is nil already counts.
func jsonPtrPtrElem(c runtime.VMCaller, v runtime.Value) *runtime.TypeDef {
	pt := c.TypeOf(v)
	if pt == nil || pt.Kind != runtime.KindPointer {
		return nil
	}
	if et, err := c.ElemOf(pt); err == nil && et != nil && et.Kind == runtime.KindPointer {
		return et
	}
	return nil
}

// jsonShapeIface decodes into an interface slot: through a pointer it
// already holds (null only when that points at another pointer), else by
// replacing the content with the literal's own shape — which an interface
// with methods cannot take.
func jsonShapeIface(c runtime.VMCaller, node *jsonDom, td *runtime.TypeDef, prior runtime.Value, ectx *jsonErrCtx) runtime.Value {
	dec := domVal(node)
	if pointee, ok := runtime.Deref(prior); ok {
		if dec == nil {
			if et := jsonPtrPtrElem(c, prior); et != nil {
				// the interface keeps its pointer; what it points at is
				// the pointer that becomes nil.
				if v := jsonShape(c, node, et, pointee, ectx); !jsonSameStorage(v, pointee) {
					runtime.SetRef(prior, v)
				}
				return prior
			}
		} else if pt := c.TypeOf(prior); pt != nil && pt.Kind == runtime.KindPointer {
			if ectx.hops >= jsonMaxPointerHops {
				if ectx.fatal == nil {
					ectx.fatal = fmt.Errorf("json: pointer indirection exceeds depth limit (self-referencing value?)")
				}
				return prior
			}
			ectx.hops++
			defer func() { ectx.hops-- }()
			return jsonShape(c, node, pt, prior, ectx)
		}
	}
	if dec == nil {
		return c.Zero(td)
	}
	if jsonIfaceHasMethods(td) {
		ectx.failAt(node.start, jsonValueName(dec), td, nil)
		return priorOr(prior, c, td)
	}
	return stdlib.ScriptVal(jsonDomDeep(node, ectx))
}
