package runtime

import "reflect"

// Slice is a slice or array value; it is an array when [ArrayTypedef]
// reports true for Typ. Use [Slice.Len] and [Slice.Cap] rather than
// len(Elems): a slice of zero-size elements may be [Slice.Virtual].
type Slice struct {
	elems []Value
	// byteCompact marks a byte-family backing stored as bytes rather
	// than one Value per element. It is still the backing array: reslices
	// slice it, writes store through it, and append within capacity
	// reaches aliases exactly like the eager element backing.
	byteCompact bool
	bytes       []byte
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

// NewByteSlice returns a compact byte-backed slice over bytes. The backing
// is kept, not copied, for the same aliasing reason as NewSlice.
func NewByteSlice(bytes []byte, typ *TypeDef) *Slice {
	return &Slice{byteCompact: true, bytes: bytes, Typ: typ}
}

// NewHostSlice is NewSlice for a slice projected from host backing:
// element stores through SetElem write the host slots too.
func NewHostSlice(elems []Value, typ *TypeDef, host reflect.Value) *Slice {
	return &Slice{elems: elems, Typ: typ, Host: host}
}

// NewHostByteSlice is NewByteSlice for a byte slice projected from host
// backing. bytes and host must describe the same backing array.
func NewHostByteSlice(bytes []byte, typ *TypeDef, host reflect.Value) *Slice {
	return &Slice{byteCompact: true, bytes: bytes, Typ: typ, Host: host}
}

// ReheaderSlice returns s's backing and representation counters under a
// different declared type. Slice-to-slice conversion uses it because Go
// shares the backing array and only re-tags the header.
func ReheaderSlice(s *Slice, typ *TypeDef) *Slice {
	return &Slice{
		elems: s.elems, byteCompact: s.byteCompact, bytes: s.bytes,
		N: s.N, CapN: s.CapN, Zero: s.Zero, Typ: typ, Host: s.Host,
	}
}

// Elems returns the element backing of an eager slice. Compact
// representations materialize a snapshot instead; callers that only read
// elements can use either shape uniformly, while mutation must go through
// SetElem or a representation-aware operation.
func (s *Slice) Elems() []Value {
	if !s.byteCompact {
		return s.elems
	}
	out := make([]Value, len(s.bytes))
	for i, b := range s.bytes {
		out[i] = ByteValue(b)
	}
	return out
}

// Elem reads element i. It is the representation-neutral form of
// Elems()[i] for a valid index.
func (s *Slice) Elem(i int64) Value {
	if s.Virtual() {
		return s.Zero
	}
	if s.byteCompact {
		return ByteValue(s.bytes[i])
	}
	return s.elems[i]
}

// CompactBytes reports whether the slice uses byte backing.
func (s *Slice) CompactBytes() bool { return s.byteCompact }

// Bytes returns the byte backing. Mutation of the returned slice mutates
// the script value's backing, matching Go's aliasing rules.
func (s *Slice) Bytes() ([]byte, bool) {
	return s.bytes, s.byteCompact
}

// ByteOf converts a byte-family element value to its byte. ok is false
// when the value is not an in-range integer.
func ByteOf(v Value) (byte, bool) {
	n, ok := Unwrap(v).(int64)
	if !ok || n < 0 || n > 255 {
		return 0, false
	}
	return byte(n), true
}

// SameElemSlot reports whether a[ai] and b[bi] are the same backing-array
// slot. ok is false when either index is outside its slice. Mixed
// representations cannot share a backing array.
func SameElemSlot(a, b *Slice, ai, bi int64) (slot bool, ok bool) {
	if ai < 0 || bi < 0 || ai >= a.Len() || bi >= b.Len() {
		return false, false
	}
	if a.byteCompact || b.byteCompact {
		if !a.byteCompact || !b.byteCompact {
			return false, true
		}
		return &a.bytes[ai] == &b.bytes[bi], true
	}
	return &a.elems[ai] == &b.elems[bi], true
}

// CloneBacking returns a shallow copy of the slice header whose backing is
// a fresh copy. Array iteration uses it for Go's evaluate-the-array-once
// rule; scalar compact bytes need no deeper element copies.
func (s *Slice) CloneBacking() *Slice {
	cp := *s
	if s.byteCompact {
		cp.bytes = append([]byte(nil), s.bytes...)
		cp.bytes = cp.bytes[:len(cp.bytes):len(cp.bytes)]
	} else if s.elems != nil {
		cp.elems = append([]Value(nil), s.elems...)
	}
	return &cp
}

func (s *Slice) materialize() {
	if !s.byteCompact {
		return
	}
	elems := make([]Value, len(s.bytes), cap(s.bytes))
	for i, b := range s.bytes {
		elems[i] = ByteValue(b)
	}
	s.elems = elems
	s.bytes = nil
	s.byteCompact = false
}

// SetElems swaps the whole element backing. It is the method form of the
// old exported field assignment for callers constructing a slice in
// place; element-level writes should use SetElem instead.
func (s *Slice) SetElems(elems []Value) {
	s.elems = elems
	s.bytes = nil
	s.byteCompact = false
}

// Reslice returns s[lo:hi] (or s[lo:hi:max] when three is true) under typ.
// The backing is shared; only the header is new.
func (s *Slice) Reslice(lo, hi, max int64, typ *TypeDef, three bool) *Slice {
	if s.byteCompact {
		var b []byte
		if three {
			b = s.bytes[lo:hi:max]
		} else {
			b = s.bytes[lo:hi]
		}
		return &Slice{byteCompact: true, bytes: b, Typ: typ, Host: s.hostReslice(lo, hi, max, three)}
	}
	if s.Virtual() {
		return &Slice{N: hi - lo, CapN: max - lo, Zero: s.Zero, Typ: typ, Host: s.hostReslice(lo, hi, max, three)}
	}
	var elems []Value
	if three {
		elems = s.elems[lo:hi:max]
	} else {
		elems = s.elems[lo:hi]
	}
	return &Slice{elems: elems, Typ: typ, Host: s.hostReslice(lo, hi, max, three)}
}

func (s *Slice) hostReslice(lo, hi, max int64, three bool) reflect.Value {
	if three {
		return s.HostReslice3(lo, hi, max)
	}
	return s.HostReslice(lo, hi)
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
	if s.byteCompact {
		return int64(len(s.bytes))
	}
	return int64(len(s.elems))
}

// Cap reports the slice's capacity: CapN for a [Slice.Virtual] slice,
// cap(Elems) otherwise.
func (s *Slice) Cap() int64 {
	if s.Virtual() {
		return s.CapN
	}
	if s.byteCompact {
		return int64(cap(s.bytes))
	}
	return int64(cap(s.elems))
}
