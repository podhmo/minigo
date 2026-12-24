package hostbridge

import (
	"reflect"
	goruntime "runtime"
	"sync"
	"unsafe"
	"weak"

	"github.com/podhmo/minigo/internal/runtime"
)

// structOrigs records the script value each fabricated *struct{...}
// projection stands for: a host that hands one back — a FuncMap func's
// argument, an `any` round-trip — restores the script object it
// started from rather than surfacing the anonymous host struct. Keys
// are projection addresses, not the projections themselves: a strong
// key would pin the whole interpreted session for the process. The
// values are weak too: a strong original makes the table itself the
// root of the session/projection cycle it exists to describe. A cleanup
// drops the entry when the projection becomes unreachable.
var structOrigs sync.Map // uintptr -> structOrigEntry

func structOrigPointer(x any) (unsafe.Pointer, bool) {
	rv := reflect.ValueOf(x)
	if !rv.IsValid() || rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil, false
	}
	return rv.UnsafePointer(), true
}

func structOrigKey(x any) (uintptr, bool) {
	p, ok := structOrigPointer(x)
	return uintptr(p), ok
}

// StructOrig reports the script value a *struct{...} projection minted
// by structDataHost stands for — for recoverers outside the vm package
// (minigo's jsonHostArg). ok is false when x is not such a projection or
// when its original has already been collected: the registry cannot pin
// the original strongly without making itself the root of the session it
// describes. The type gate precedes the lookup: an unhashable x (a slice
// or map payload) would panic in sync.Map.
func StructOrig(x any) (runtime.Value, bool) {
	rt := reflect.TypeOf(x)
	if rt == nil || rt.Kind() != reflect.Pointer {
		return nil, false
	}
	if et := rt.Elem(); et.Kind() != reflect.Struct || et.Name() != "" {
		return nil, false
	}
	key, ok := structOrigKey(x)
	if !ok {
		return nil, false
	}
	if ent, ok := structOrigs.Load(key); ok {
		if orig := ent.(structOrigEntry).orig.Value(); orig != nil {
			return orig, true
		}
	}
	return nil, false
}

type structOrigCleanupArg struct {
	key   uintptr
	token *structOrigToken
}

func forgetStructOrig(arg structOrigCleanupArg) {
	if cur, ok := structOrigs.Load(arg.key); ok && cur.(structOrigEntry).token == arg.token {
		structOrigs.CompareAndDelete(arg.key, cur)
	}
}

// RecordStructOrig stores the script value a fabricated *struct{...}
// projection stands for; structDataHost in vm mints the projections.
func RecordStructOrig(x any, orig runtime.Value) {
	key, ok := structOrigKey(x)
	if !ok {
		return
	}
	w, ok := makeWeakStructOrig(orig)
	if !ok {
		return
	}
	token := &structOrigToken{}
	ent := structOrigEntry{orig: w, token: token}
	structOrigs.Store(key, ent)
	// The key deliberately does not keep x alive, and the table entry keeps
	// orig only weakly; strong ownership would make this process-wide table
	// the root of the very session/projection cycle it describes.
	// AddCleanup, unlike a finalizer, has no dependency-ordering problem
	// with object cycles. The projection has an anonymous dynamic type, so
	// attach through a non-dereferenced byte pointer; the cleanup receives
	// only the address key, never the object.
	p, _ := structOrigPointer(x)
	goruntime.AddCleanup((*byte)(p), forgetStructOrig, structOrigCleanupArg{key: key, token: token})
}

// newStructProjection allocates typ inside a wrapper carrying its script
// original. The host sees only the interior *typ pointer, so neither the
// projection's reflect type nor its formatted fields change, while the
// allocation itself ties the original's lifetime exactly to the projection.
func newStructProjection(typ reflect.Type, orig runtime.Value) reflect.Value {
	boxTyp := reflect.StructOf([]reflect.StructField{
		{Name: "P", Type: typ},
		{Name: "_", Type: anyType, PkgPath: "github.com/podhmo/minigo/internal/vm"},
	})
	box := reflect.New(boxTyp)
	fv := box.Elem().Field(1)
	reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem().Set(reflect.ValueOf(orig))
	return box.Elem().Field(0).Addr()
}

// weakStructOrig is the registry-side reference to a projection's script
// original. The process-wide table must not own that original, or it
// becomes the root of the session/projection cycle it exists to describe;
// the host call's identity walk owns the strong round-trip lifetime.
type structOrigToken struct{ _ byte }

// structOrigEntry pairs the weak original with a registration token:
// a cleanup for an old projection must not delete the entry minted when a
// later projection reuses its address before the old cleanup runs.
type structOrigEntry struct {
	orig  weakStructOrig
	token *structOrigToken
}

type weakStructOrig struct {
	st    weak.Pointer[runtime.Struct]
	cell  weak.Pointer[runtime.Cell]
	field weak.Pointer[runtime.FieldRef]
	index weak.Pointer[runtime.IndexRef]
	deref weak.Pointer[runtime.DerefRef]
}

func makeWeakStructOrig(v runtime.Value) (weakStructOrig, bool) {
	switch x := v.(type) {
	case *runtime.Struct:
		return weakStructOrig{st: weak.Make(x)}, true
	case *runtime.Cell:
		return weakStructOrig{cell: weak.Make(x)}, true
	case *runtime.FieldRef:
		return weakStructOrig{field: weak.Make(x)}, true
	case *runtime.IndexRef:
		return weakStructOrig{index: weak.Make(x)}, true
	case *runtime.DerefRef:
		return weakStructOrig{deref: weak.Make(x)}, true
	}
	return weakStructOrig{}, false
}

func (w weakStructOrig) Value() runtime.Value {
	if v := w.st.Value(); v != nil {
		return v
	}
	if v := w.cell.Value(); v != nil {
		return v
	}
	if v := w.field.Value(); v != nil {
		return v
	}
	if v := w.index.Value(); v != nil {
		return v
	}
	if v := w.deref.Value(); v != nil {
		return v
	}
	return nil
}
