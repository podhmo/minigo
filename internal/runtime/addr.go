package runtime

import (
	"go/ast"
	"reflect"
	goruntime "runtime"
	"strings"
	"sync"
	"unsafe"
	"weak"
)

// AddrOf returns the address that identifies what v refers to, as
// reflect.Value.Pointer reports it: two values share an address only if they
// share a pointee, a backing array, a map, a channel or the code of a
// function. ok is false when v is not such a value, or its target does not
// resolve. [FuncAt] finds the function again; no other address is converted
// back. While the pointer is held, no other value gets the same address.
func AddrOf(v Value) (addr unsafe.Pointer, ok bool) {
	ptr := func(p any) (unsafe.Pointer, bool) { return reflect.ValueOf(p).UnsafePointer(), true }
	switch x := Unwrap(v).(type) {
	case *Function:
		return funcAddr(x, x.Decl, false), true
	case *Closure:
		// closures of one literal share their code, whatever they capture
		return funcAddr(x.Fn, x.Fn.Decl, false), true
	case *BoundMethod:
		return funcAddr(x.Fn, x.Fn.Decl, true), true
	case *BuiltinFunc:
		if x.Target != nil {
			t := reflect.ValueOf(x.Target)
			if t.Kind() == reflect.Func && !t.IsNil() {
				// an adapter written for minigo may be shared by several members
				if f := goruntime.FuncForPC(t.Pointer()); f != nil && !strings.HasPrefix(f.Name(), "github.com/podhmo/minigo/") {
					return t.UnsafePointer(), true
				}
			}
		}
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
	return nil, false
}

// elemAddr is the address of element i, which may lie between the length
// and the capacity. ok is false for storage that has no addresses: an empty
// backing array or zero-size elements.
func (s *Slice) elemAddr(i int64) (addr unsafe.Pointer, ok bool) {
	switch {
	case s.virtual != nil:
		return nil, false
	case s.byteCompact && i < int64(cap(s.bytes)):
		return unsafe.Pointer(&s.bytes[:i+1][i]), true
	case !s.byteCompact && i < int64(cap(s.elems)):
		return unsafe.Pointer(&s.elems[:i+1][i]), true
	}
	return nil, false
}

// funcAddrs resolves the address AddrOf gave for a function back to it. The
// pointers are weak, so asking for an address does not keep an engine alive.
var funcAddrs sync.Map // uintptr -> funcAt

type funcAt struct {
	fn weak.Pointer[Function]
	FuncRef
}

// FuncRef describes the function at an address.
type FuncRef struct {
	Fn *Function
	// Bound is set for a method value, which go calls through a wrapper.
	Bound bool
	// Wrapper is the symbol of the wrapper that go generates to call Fn as
	// a method of another type, or "".
	Wrapper string
}

// funcAddr is the address of fn's code, which is that of its declaration
// when it has one. A method value has an address apart from its method's.
func funcAddr(fn *Function, decl *ast.FuncDecl, bound bool) unsafe.Pointer {
	addr := unsafe.Pointer(fn)
	if decl != nil {
		addr = unsafe.Pointer(decl)
	}
	if bound {
		addr = unsafe.Add(addr, 1)
	}
	funcAddrs.Store(uintptr(addr), funcAt{weak.Make(fn), FuncRef{Bound: bound}})
	return addr
}

// wrapperAddrs holds a byte per wrapper, whose address is the wrapper's.
var wrapperAddrs sync.Map // wrapperKey -> *byte

type wrapperKey struct {
	fn     weak.Pointer[Function]
	symbol string
}

// WrapperAddr is the address of the wrapper named symbol that go generates
// to call fn as a method of a type that embeds the receiver of fn, or of the
// pointer to it.
func WrapperAddr(fn *Function, symbol string) unsafe.Pointer {
	key := wrapperKey{weak.Make(fn), symbol}
	p, ok := wrapperAddrs.Load(key)
	if !ok {
		p, _ = wrapperAddrs.LoadOrStore(key, new(byte))
	}
	addr := unsafe.Pointer(p.(*byte))
	funcAddrs.Store(uintptr(addr), funcAt{key.fn, FuncRef{Wrapper: symbol}})
	return addr
}

// FuncAt returns the function whose address AddrOf or WrapperAddr reported
// as addr. ok is false for any other address.
func FuncAt(addr uintptr) (ref FuncRef, ok bool) {
	v, ok := funcAddrs.Load(addr)
	if !ok {
		return FuncRef{}, false
	}
	at := v.(funcAt)
	ref = at.FuncRef
	ref.Fn = at.fn.Value()
	return ref, ref.Fn != nil
}

// StringPtr is the pointer to the bytes of S that the data word of a
// string header holds. Scripts see it boxed in a [GoValue], as an
// unsafe.Pointer.
type StringPtr struct{ S string }

// Addr is the address of the first byte. A string and its substrings
// share memory, so the distance between two of them is their offset.
func (p *StringPtr) Addr() uintptr { return uintptr(unsafe.Pointer(unsafe.StringData(p.S))) }

// ContentKey makes two pointers to the same byte equal.
func (p *StringPtr) ContentKey() any { return p.Addr() }
