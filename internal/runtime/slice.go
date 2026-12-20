package runtime

import "reflect"

// Slice is a slice or array value; it is an array when [ArrayTypedef]
// reports true for Typ. Use [Slice.Len] and [Slice.Cap] rather than
// len(Elems): a slice of zero-size elements may be [Slice.Virtual].
type Slice struct {
	elems []Value
	// N is the logical length of a virtual slice, whose zero-size
	// elements are not stored: make([]struct{}, n) allocates nothing for
	// any n, like Go's zerobase ($GOROOT/test/fixedbugs/issue29190.go).
	// Index reads yield Zero and element writes are unobservable (a
	// zero-size type has a single value). CapN is the logical capacity
	// and can exceed N — a cap-preserving reslice (s[:0]) or a
	// within-capacity append keeps it — so virtual-ness is a property
	// of the representation, not of N: N > 0 || CapN > 0.
	N, CapN int64
	Zero    Value
	// Typ is the declared slice type when one is known (a named literal or
	// a `var s S` bind): element stores re-coerce and named slice types
	// keep their identity on rebinds.
	Typ *TypeDef
	// Host, when valid, is the host slice or array this Slice was
	// unboxed from (`buf.Bytes()`, an unnamed host slice field or map
	// element): element stores through SetElem write its backing, like
	// Go's shared array.
	Host reflect.Value
}

// NewSlice returns a slice value over elems. The backing is kept, not
// copied: slices constructed over a shared backing keep Go's aliasing.
func NewSlice(elems []Value, typ *TypeDef) *Slice {
	return &Slice{elems: elems, Typ: typ}
}

// NewHostSlice is NewSlice for a slice projected from host backing:
// element stores through SetElem write the host slots too.
func NewHostSlice(elems []Value, typ *TypeDef, host reflect.Value) *Slice {
	return &Slice{elems: elems, Typ: typ, Host: host}
}

// ReheaderSlice returns s's backing and representation counters under a
// different declared type. Slice-to-slice conversion uses it because Go
// shares the backing array and only re-tags the header.
func ReheaderSlice(s *Slice, typ *TypeDef) *Slice {
	return &Slice{elems: s.elems, N: s.N, CapN: s.CapN, Zero: s.Zero, Typ: typ, Host: s.Host}
}

// Elems returns the element backing of an eager slice. Compact
// representations materialize a snapshot instead; callers that only read
// elements can use either shape uniformly, while mutation must go through
// SetElem or a representation-aware operation.
func (s *Slice) Elems() []Value {
	return s.elems
}

// Elem reads element i. It is the representation-neutral form of
// Elems()[i] for a valid index.
func (s *Slice) Elem(i int64) Value {
	if s.Virtual() {
		return s.Zero
	}
	return s.elems[i]
}

// SetElems swaps the whole element backing. It is the method form of the
// old exported field assignment for callers constructing a slice in
// place; element-level writes should use SetElem instead.
func (s *Slice) SetElems(elems []Value) {
	s.elems = elems
}

// Virtual reports whether the slice holds zero-size elements that are not
// stored: Elems is empty while N and CapN carry the logical length and
// capacity. A virtual slice resliced to length and capacity 0 reports
// false; it is then an ordinary empty slice.
func (s *Slice) Virtual() bool { return s.N > 0 || s.CapN > 0 }

// Len reports the slice's length: N for a [Slice.Virtual] slice,
// len(Elems) otherwise.
func (s *Slice) Len() int64 {
	if s.Virtual() {
		return s.N
	}
	return int64(len(s.elems))
}

// Cap reports the slice's capacity: CapN for a [Slice.Virtual] slice,
// cap(Elems) otherwise.
func (s *Slice) Cap() int64 {
	if s.Virtual() {
		return s.CapN
	}
	return int64(cap(s.elems))
}
