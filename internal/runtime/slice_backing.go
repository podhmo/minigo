package runtime

import "reflect"

// virtualBacking is the sparse representation of a zero-size element
// slice. Its fields are immutable after construction, so a reslice or
// reheader can share the entry until it replaces the logical extent.
type virtualBacking struct {
	N, CapN int64
	Zero    Value
}

// NewVirtualSlice returns a slice whose zero-size elements are not stored.
// A zero-length, zero-capacity extent is an ordinary empty slice, matching
// the representation boundary of a reslice such as s[:0:0].
func NewVirtualSlice(n, capN int64, zero Value, typ *TypeDef) *Slice {
	return newVirtualSlice(n, capN, zero, typ, reflect.Value{})
}

func newVirtualSlice(n, capN int64, zero Value, typ *TypeDef, host reflect.Value) *Slice {
	out := &Slice{Typ: typ, Host: host}
	if n > 0 || capN > 0 {
		out.virtual = &virtualBacking{N: n, CapN: capN, Zero: zero}
	}
	return out
}
