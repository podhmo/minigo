package runtime

import (
	"reflect"
	"unsafe"
)

// AddrOf returns the address that identifies what v refers to, as
// reflect.Value.Pointer reports it: two values share an address only if they
// share a pointee, a backing array, a map, a channel or the code of a
// function. ok is false when v is not such a value, or its target does not
// resolve. The address is only for comparison; it is never converted back.
func AddrOf(v Value) (addr uintptr, ok bool) {
	ptr := func(p any) (uintptr, bool) { return reflect.ValueOf(p).Pointer(), true }
	switch x := Unwrap(v).(type) {
	case *Function:
		return ptr(x)
	case *Closure:
		// closures of one literal share their code, whatever they capture
		if x.Fn != nil && x.Fn.Decl != nil {
			return ptr(x.Fn.Decl)
		}
		return ptr(x.Fn)
	case *BoundMethod:
		return ptr(x.Fn)
	case *BuiltinFunc:
		return ptr(x)
	case *Map:
		return ptr(x.mapStore)
	case *Chan:
		return ptr(x.C)
	case *Cell:
		return ptr(x)
	case *FieldRef:
		if st, i, ok := x.Find(); ok {
			return ptr(&st.Fields[i])
		}
	case *IndexRef:
		s := x.Slice()
		i, isInt := Unwrap(x.Key).(int64)
		if s != nil && isInt && 0 <= i && i < s.Len() {
			return s.elemAddr(i)
		}
	case *DerefRef:
		if loc, ok := x.loc(); ok {
			return AddrOf(loc)
		}
	case *Slice:
		return x.elemAddr(0)
	}
	return 0, false
}

// elemAddr is the address of element i, which may lie between the length
// and the capacity. ok is false for storage that has no addresses: an empty
// backing array or zero-size elements.
func (s *Slice) elemAddr(i int64) (addr uintptr, ok bool) {
	switch {
	case s.virtual != nil:
		return 0, false
	case s.byteCompact && i < int64(cap(s.bytes)):
		return uintptr(unsafe.Pointer(&s.bytes[:i+1][i])), true
	case !s.byteCompact && i < int64(cap(s.elems)):
		return uintptr(unsafe.Pointer(&s.elems[:i+1][i])), true
	}
	return 0, false
}
