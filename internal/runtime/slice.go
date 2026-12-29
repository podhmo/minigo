package runtime

import (
	"go/ast"
	"go/constant"
	"reflect"
)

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
	// virtual carries the logical extent and single value of a zero-size
	// element slice. Keeping these uncommon fields behind one pointer
	// leaves the Slice header itself in the same allocation size class it
	// had before compact byte backing was added.
	virtual *virtualBacking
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

// PackElems is NewSlice over elements the caller just built and shares
// with nobody: a []byte takes the compact byte backing every other []byte
// has, so converting it to a host byte slice type shares the array.
func PackElems(elems []Value, typ *TypeDef) *Slice {
	if !ByteSliceTyp(typ) {
		return NewSlice(elems, typ)
	}
	bs := make([]byte, len(elems))
	for i, e := range elems {
		b, ok := ByteOf(e)
		if !ok {
			return NewSlice(elems, typ)
		}
		bs[i] = b
	}
	return NewByteSlice(bs, typ)
}

// byteSliceTyp is the shared []byte spelling a string->[]byte
// projection carries: anonymous, element byte.
var byteSliceTyp = &TypeDef{Kind: KindSlice, Anon: &ast.ArrayType{Elt: ast.NewIdent("byte")}}

// BytesOf copies s into a script []byte whose elements ride the shared
// byte-tagged values. Conversions (builtin, reflect.Value.Convert,
// unsafe.StringData's backing) produce this one shape so DeepEqual and
// friends see identical values no matter which path built them.
func BytesOf(s string) *Slice {
	return NewByteSlice([]byte(s), byteSliceTyp)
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

// ByteTyp reports whether td is exactly the predeclared byte/uint8
// element type — a user-defined byte-kind type must keep its element tag.
func ByteTyp(td *TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Name != "" {
		// A declaration can shadow the predeclared name (`type byte
		// string`). Only the universe-scope typedef has no declaration
		// site or package identity.
		if td.Spec != nil || td.Pkg != nil || td.File != nil || td.Local {
			return false
		}
		return TypIdenticalStrict(td, BasicTypedef("byte"))
	}
	if id, ok := TypeExpr(td).(*ast.Ident); ok {
		return id.Name == "byte" || id.Name == "uint8"
	}
	return false
}

// ByteSliceTyp reports whether td is a byte/uint8 slice shape.
func ByteSliceTyp(td *TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Elem != nil {
		return ByteTyp(td.Elem)
	}
	at, ok := TypeExpr(td).(*ast.ArrayType)
	if !ok {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	if !ok {
		return false
	}
	if arg, ok := td.Binds[id.Name].(*TypeDef); ok {
		return ByteTyp(arg) // []T of a generic function
	}
	return id.Name == "byte" || id.Name == "uint8"
}

// ByteOf converts a byte-family element value to its byte. ok is false
// when the value is not an in-range integer.
func ByteOf(v Value) (byte, bool) {
	var n int64
	switch x := Unwrap(v).(type) {
	case int64:
		n = x
	case *UConst:
		if x.V.Kind() != constant.Int {
			return 0, false
		}
		if x.Wrap || len(x.WrapOps) != 0 {
			iv, ok := WrapReplayAtKind(x, reflect.Uint8)
			if !ok {
				return 0, false
			}
			return byte(iv), true
		}
		iv, ok := constant.Int64Val(x.V)
		if !ok {
			return 0, false
		}
		n = iv
	default:
		return 0, false
	}
	if n < 0 || n > 255 {
		return 0, false
	}
	return byte(n), true
}

// ReheaderSlice returns s's backing and representation counters under a
// different declared type. Slice-to-slice conversion uses it because Go
// shares the backing array and only re-tags the header.
func ReheaderSlice(s *Slice, typ *TypeDef) *Slice {
	return &Slice{
		elems: s.elems, byteCompact: s.byteCompact, bytes: s.bytes,
		virtual: s.virtual, Typ: typ, Host: s.Host,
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
		return s.virtual.Zero
	}
	if s.byteCompact {
		return ByteValue(s.bytes[i])
	}
	return s.elems[i]
}

// Len reports the slice's length: N for a [Slice.Virtual] slice,
// len(Elems) otherwise.
func (s *Slice) Len() int64 { return s.measure(true) }

// Cap reports the slice's capacity: CapN for a [Slice.Virtual] slice,
// cap(Elems) otherwise.
func (s *Slice) Cap() int64 { return s.measure(false) }

func (s *Slice) measure(length bool) int64 {
	if s.Virtual() {
		if length {
			return s.virtual.N
		}
		return s.virtual.CapN
	}
	if s.byteCompact {
		if length {
			return int64(len(s.bytes))
		}
		return int64(cap(s.bytes))
	}
	if length {
		return int64(len(s.elems))
	}
	return int64(cap(s.elems))
}

// AppendByteSlice appends byte backing using growslice's capacity rule.
// Within capacity the returned backing aliases old, like Go append.
func AppendByteSlice(old, add []byte, typ *TypeDef, hadSpread bool) *Slice {
	newLen := len(old) + len(add)
	var out []byte
	if newLen > cap(old) {
		tc := GrowSliceCap(newLen, len(old), cap(old), 1, true, hadSpread)
		out = make([]byte, newLen, tc)
		copy(out, old)
		copy(out[len(old):], add)
	} else {
		out = append(old, add...)
	}
	return NewByteSlice(out, typ)
}

// CompactBytes reports whether the slice uses byte backing.
func (s *Slice) CompactBytes() bool { return s.byteCompact }

// Bytes returns the byte backing. Mutation of the returned slice mutates
// the script value's backing, matching Go's aliasing rules.
func (s *Slice) Bytes() ([]byte, bool) {
	return s.bytes, s.byteCompact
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

// CloneBytes copies a byte backing while preserving the nil/empty
// distinction and capping the clone at its length.
func CloneBytes(x []byte) []byte {
	if x == nil {
		return nil
	}
	// A fresh exact-length allocation deliberately avoids x[:0:0]: cloning
	// a zero-length subslice through that form keeps the original backing
	// array live through the shared data pointer (go.dev/issue/68488).
	return append(make([]byte, 0, len(x)), x...)
}

// CloneBytesFull copies a byte backing including spare capacity, so the
// clone's len and cap both match the source header.
func CloneBytesFull(x []byte) []byte {
	if x == nil {
		return nil
	}
	full := make([]byte, cap(x))
	copy(full, x[:cap(x)])
	return full[:len(x)]
}

// CloneBacking returns a shallow copy of the slice header whose backing is
// a fresh copy. Array iteration uses it for Go's evaluate-the-array-once
// rule; scalar compact bytes need no deeper element copies.
func (s *Slice) CloneBacking() *Slice {
	cp := *s
	cp.Host = reflect.Value{}
	if s.byteCompact {
		cp.bytes = CloneBytes(s.bytes)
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
		return newVirtualSlice(hi-lo, max-lo, s.virtual.Zero, typ, s.hostReslice(lo, hi, max, three))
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
// stored: Elems is empty while the virtual backing carries the logical
// length and capacity. A virtual slice resliced to length and capacity 0
// reports false; it is then an ordinary empty slice.
func (s *Slice) Virtual() bool { return s.virtual != nil }

// ZeroValue returns the single zero-size element value of a virtual slice,
// or nil for a stored-element slice.
func (s *Slice) ZeroValue() Value {
	if s.virtual == nil {
		return nil
	}
	return s.virtual.Zero
}
