package minireflect

import (
	"reflect"
	"strings"
	"sync/atomic"
	"unsafe"

	"github.com/podhmo/minigo/internal/runtime"
)

// atomicBox is the value of a sync/atomic.Value or a sync/atomic.Pointer[T],
// which package stdlib/atomic implements itself.
type atomicBox interface {
	Snapshot() (v any, pointer bool)
}

// atomicType returns the struct type whose fields the type td has when rt, its
// host type, is an atomicBox, and nil otherwise. The fields of a Pointer[T]
// are those of a Pointer[byte]: only the blank first one tells them apart.
func atomicType(td *runtime.TypeDef, rt reflect.Type) reflect.Type {
	if rt == nil || !reflect.PointerTo(rt).Implements(reflect.TypeFor[atomicBox]()) {
		return nil
	}
	if strings.HasPrefix(td.Name, "sync/atomic.Pointer") {
		return reflect.TypeFor[atomic.Pointer[byte]]()
	}
	return reflect.TypeFor[atomic.Value]()
}

// atomicStruct returns a struct with the fields of the type that box stands
// for. An atomic.Value that holds something holds true here; atomicValue
// returns what it is.
func atomicStruct(box atomicBox) reflect.Value {
	x, pointer := box.Snapshot()
	if !pointer {
		var v atomic.Value
		if x != nil {
			v.Store(true)
		}
		return reflect.ValueOf(&v).Elem()
	}
	var p atomic.Pointer[byte]
	if x != nil {
		p.Store((*byte)(pointee(x)))
	}
	return reflect.ValueOf(&p).Elem()
}

// pointee returns an address for the pointer x, the same one each time that x
// is the same pointer.
func pointee(x any) unsafe.Pointer {
	if orig, ok := runtime.OpaqueKeyOrig(x); ok {
		x = orig
	}
	x = runtime.Unwrap(x)
	if gv, ok := x.(*runtime.GoValue); ok {
		x = gv.V
	}
	if rv := reflect.ValueOf(x); rv.Kind() == reflect.Pointer && !rv.IsNil() {
		return rv.UnsafePointer()
	}
	return unsafe.Pointer(&unknownAddr)
}

// atomicValue returns what the sync/atomic.Value v holds; ok is false when v
// is not one.
func (v *RValue) atomicValue() (x runtime.Value, ok bool) {
	gv, isHost := runtime.Unwrap(v.get()).(*runtime.GoValue)
	if !isHost {
		return nil, false
	}
	box, isBox := gv.V.(atomicBox)
	if !isBox {
		return nil, false
	}
	x, pointer := box.Snapshot()
	if orig, isKey := runtime.OpaqueKeyOrig(x); isKey {
		x = orig
	}
	if x == nil {
		x = runtime.Nil{}
	}
	return x, !pointer
}
