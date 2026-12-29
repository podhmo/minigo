package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
)

// NumberPtr is what (*T)(unsafe.Pointer(p)) points at for a number type T,
// among which bool counts as one of a byte,
// when p points at a number of another type: the T whose bytes start there,
// in the memory of a little-endian machine. A script holds it in a
// [GoValue].
type NumberPtr struct {
	ref  Value // the pointer to the variable, or to the element, at the start
	from reflect.Kind
	kind reflect.Kind
	typ  *TypeDef
}

var numberSizes = map[reflect.Kind]int64{
	reflect.Bool: 1,
	reflect.Int8: 1, reflect.Int16: 2, reflect.Int32: 4, reflect.Int64: 8, reflect.Int: 8,
	reflect.Uint8: 1, reflect.Uint16: 2, reflect.Uint32: 4, reflect.Uint64: 8, reflect.Uint: 8, reflect.Uintptr: 8,
	reflect.Float32: 4, reflect.Float64: 8,
}

// NewNumberPtr returns the pointer to the number of type typ at ref, a
// pointer to a number. from and to name the predeclared types that underlie
// the number at ref and typ. ok is false when one of them names no number.
func NewNumberPtr(ref Value, from, to string, typ *TypeDef) (p *GoValue, ok bool) {
	fk, tk := numberKind(from), numberKind(to)
	if numberSizes[fk] == 0 || numberSizes[tk] == 0 {
		return nil, false
	}
	return &GoValue{V: &NumberPtr{ref: ref, from: fk, kind: tk, typ: typ}}, true
}

func numberKind(name string) reflect.Kind {
	if name == "bool" {
		return reflect.Bool
	}
	return basicIfaceKinds[name]
}

// NumberPtrOf returns the NumberPtr that v, a pointer of a script, is.
func NumberPtrOf(v Value) (*NumberPtr, bool) {
	gv, ok := Unwrap(v).(*GoValue)
	if !ok {
		return nil, false
	}
	p, ok := gv.V.(*NumberPtr)
	return p, ok
}

// Origin is the pointer that p was made of.
func (p *NumberPtr) Origin() Value { return p.ref }

// Typ is the type of the number.
func (p *NumberPtr) Typ() *TypeDef { return p.typ }

// ContentKey makes two pointers to the same number equal.
func (p *NumberPtr) ContentKey() any {
	return struct {
		at   any
		kind reflect.Kind
	}{RefKey(p.ref), p.kind}
}

// elems returns the pointers to the variables whose bytes p covers: the one
// at ref, and the elements after it when that is an element.
func (p *NumberPtr) elems() []Value {
	n := (numberSizes[p.kind] + numberSizes[p.from] - 1) / numberSizes[p.from]
	out := []Value{p.ref}
	r, isElem := p.ref.(*IndexRef)
	if n > 1 && isElem && r.Slice() != nil {
		if i, ok := Unwrap(r.Key).(int64); ok {
			s := r.Slice()
			for j := i + 1; j < i+n && j < s.Cap(); j++ {
				out = append(out, &IndexRef{Base: s.Reslice(0, s.Cap(), s.Cap(), s.Typ, true), Key: j})
			}
		}
	}
	if int64(len(out)) < n {
		panic(fmt.Errorf("unsafe: a %s goes past the end of the %d values of type %s at the pointer", p.kind, len(out), p.from))
	}
	return out
}

// Load implements [Location].
func (p *NumberPtr) Load() (Value, bool) {
	var mem [16]byte
	for i, e := range p.elems() {
		v, ok := Deref(e)
		if !ok {
			return nil, false
		}
		bits, ok := NumberBits(p.from, v)
		if !ok {
			return nil, false
		}
		binary.LittleEndian.PutUint64(mem[int64(i)*numberSizes[p.from]:], bits)
	}
	return Tag(p.typ, NumberOf(p.kind, binary.LittleEndian.Uint64(mem[:]))), true
}

// Store implements [Location].
func (p *NumberPtr) Store(v Value) bool {
	bits, ok := NumberBits(p.kind, v)
	if !ok {
		return false
	}
	size, from := numberSizes[p.kind], numberSizes[p.from]
	for i, e := range p.elems() {
		old, ok := Deref(e)
		if !ok {
			return false
		}
		word, ok := NumberBits(p.from, old)
		if !ok {
			return false
		}
		var mem [8]byte
		binary.LittleEndian.PutUint64(mem[:], word)
		for j := range min(from, size-int64(i)*from) {
			mem[j] = byte(bits >> (8 * (int64(i)*from + j)))
		}
		x := NumberOf(p.from, binary.LittleEndian.Uint64(mem[:]))
		if n, ok := old.(*Named); ok {
			x = Tag(n.Typ, x)
		}
		if !SetRef(e, x) {
			return false
		}
	}
	return true
}

// NumberBits returns the memory of v, a number of kind k.
func NumberBits(k reflect.Kind, v Value) (uint64, bool) {
	var bits uint64
	switch x := Unwrap(v).(type) {
	case bool:
		if x {
			bits = 1
		}
	case int64:
		bits = uint64(x)
	case float64:
		bits = math.Float64bits(x)
		if k == reflect.Float32 {
			bits = uint64(math.Float32bits(float32(x)))
		}
	default:
		return 0, false
	}
	return bits, true
}

// NumberOf returns the number of kind k whose memory starts with bits.
func NumberOf(k reflect.Kind, bits uint64) Value {
	switch k {
	case reflect.Bool:
		return bits&1 != 0
	case reflect.Float32:
		return float64(math.Float32frombits(uint32(bits)))
	case reflect.Float64:
		return math.Float64frombits(bits)
	case reflect.Int8:
		return int64(int8(bits))
	case reflect.Int16:
		return int64(int16(bits))
	case reflect.Int32:
		return int64(int32(bits))
	case reflect.Uint8:
		return int64(uint8(bits))
	case reflect.Uint16:
		return int64(uint16(bits))
	case reflect.Uint32:
		return int64(uint32(bits))
	}
	return int64(bits)
}
