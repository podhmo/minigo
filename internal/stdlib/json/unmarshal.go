package stdjson

import (
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// jsonUnmarshalHostVal tries the UnmarshalJSON pointer method on a
// host value box: it mints an address box over a copy of the pointee
// (gc's indirect reaches pointer methods because &x is addressable),
// calls through it, then writes the new pointee back through dst.
// held is the script value carrying the Named tag the write-back
// must keep. done is false when no such method exists.
func jsonUnmarshalHostVal(v runtime.VMCaller, data []byte, pointee, held, dst runtime.Value) (runtime.Value, bool, error) {
	gv, ok := runtime.Unwrap(pointee).(*runtime.GoValue)
	if !ok {
		return nil, false, nil
	}
	rv := reflect.ValueOf(gv.V)
	if !rv.IsValid() || rv.Kind() == reflect.Pointer {
		return nil, false, nil
	}
	pv := reflect.New(rv.Type())
	pv.Elem().Set(rv)
	m, ok := runtime.IfaceMember(v, &runtime.GoValue{V: pv.Interface()}, "UnmarshalJSON")
	if !ok || !jsonUnmarshalShape(m) {
		return nil, false, nil
	}
	r, cerr := v.Call(m, []runtime.Value{stdlib.ScriptVal(data)})
	if cerr != nil {
		return nil, true, cerr
	}
	var back runtime.Value = &runtime.GoValue{V: pv.Elem().Interface()}
	if n, ok := held.(*runtime.Named); ok && n.Typ != nil {
		back = runtime.Tag(n.Typ, back)
	}
	runtime.SetRef(dst, back)
	return jsonErrResult(r), true, nil
}

func jsonUnmarshalShape(m runtime.Value) bool {
	b, ok := m.(*runtime.BoundMethod)
	if !ok {
		return true
	}
	if b.Fn == nil || b.Fn.Decl == nil || b.Fn.Decl.Type == nil {
		return false
	}
	ft := b.Fn.Decl.Type
	return runtime.FieldListLen(ft.Params) == 1 && ft.Results != nil && len(ft.Results.List) == 1
}

// jsonAllocPointee builds the pointee gc's indirect() allocates for a
// nil pointer of type ptd: a cell holding the element's zero —
// recursively a fresh cell when the element is itself a pointer, so
// **T allocates a *T pointing at a fresh T.
func jsonAllocPointee(c runtime.ElemZeroTyper, ptd *runtime.TypeDef) runtime.Value {
	if ptd == nil || ptd.Kind != runtime.KindPointer {
		return nil
	}
	z := c.ElemZero(ptd)
	if z == nil {
		return nil
	}
	if et := c.TypeOf(z); et != nil && et.Kind == runtime.KindPointer {
		inner := jsonAllocPointee(c, et)
		if inner == nil {
			return nil
		}
		return &runtime.Cell{Elem: inner}
	}
	return &runtime.Cell{Elem: z}
}

// jsonNilish reports a nil pointer/interface payload — a cell or a
// named wrapper keeps the verdict of the value it carries so a nil
// *T inside one still reads as nil.
func jsonNilish(v runtime.Value) bool {
	_, ok := stdlib.PeelNil(v)
	return ok
}

// jsonErrResult unwraps the single `error` a script UnmarshalJSON
// returns: a nil-ish payload becomes NIL, anything else is the script
// error value itself.
func jsonErrResult(r runtime.Value) runtime.Value {
	if t, ok := r.(*runtime.Tuple); ok {
		if len(t.Elems) == 1 {
			r = t.Elems[0]
		}
	}
	switch r.(type) {
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		return runtime.NIL
	}
	return r
}

// priorOr keeps the previous value on a decode failure, like gc leaving
// the destination untouched at a type mismatch; without a prior the
// typedef's zero is the fallback.
//
// unmarshalRecv picks the receiver cell for a script unmarshaler
// method: a Cell prior is already the addressable decode target, a nil
// prior decodes into a fresh zero slot, and a bare value decodes through
// a cell around it — a whole-value `*u = ...` assignment in the method
// reaches the field through the returned cell.
func unmarshalRecv(prior runtime.Value, c runtime.Zeroer, td *runtime.TypeDef) (runtime.Value, *runtime.Cell) {
	switch p := prior.(type) {
	case *runtime.Cell:
		// a typaless slot stores `*t = underlying` uncoerced — the decode
		// target's declared type is td, so fill it in.
		if p.DeclaredTyp() == nil {
			p.Typ = td
		}
		return p, nil
	case nil:
		cell := &runtime.Cell{Elem: c.Zero(td), Typ: td}
		return cell, cell
	default:
		// the decode slot is always addressable — a bare struct prior
		// still sees the pointer method set, like gc handing the method
		// the field's own address. Typ makes `*t = ...` coerce to the
		// declared type (e.g. []string -> a named slice type).
		cell := &runtime.Cell{Elem: prior, Typ: td}
		return cell, cell
	}
}

func priorOr(prior runtime.Value, c runtime.Zeroer, td *runtime.TypeDef) runtime.Value {
	if prior != nil {
		return prior
	}
	return c.Zero(td)
}
