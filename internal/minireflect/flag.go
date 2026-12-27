package minireflect

import (
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// The bits of the flag field of a reflect.Value that go-spew reads and
// changes through unsafe, and that packages copied from it do.
const (
	flagStickyRO = 1 << 5
	flagEmbedRO  = 1 << 6
	flagIndir    = 1 << 7
	flagAddr     = 1 << 8
	flagRO       = flagStickyRO | flagEmbedRO
)

// flagOffset is where that field is in a reflect.Value.
var flagOffset = func() int64 {
	f, ok := reflect.TypeFor[reflect.Value]().FieldByName("flag")
	if !ok {
		return -1
	}
	return int64(f.Offset)
}()

// flagWord is what a pointer to the flag field of a script's reflect.Value
// variable points at. ref is the pointer to that variable.
type flagWord struct{ ref runtime.Value }

// flagWordAt returns the pointer off bytes into the variable ref points at,
// when that is the flag field of a reflect.Value.
func flagWordAt(ref runtime.Value, off int64) (runtime.Value, bool) {
	if off != flagOffset {
		return nil, false
	}
	w := &flagWord{ref: ref}
	if _, ok := w.value(); !ok {
		return nil, false
	}
	return &runtime.GoValue{V: w}, true
}

func (w *flagWord) value() (*RValue, bool) {
	x, ok := runtime.Deref(w.ref)
	if !ok {
		return nil, false
	}
	gv, ok := runtime.Unwrap(x).(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	v, ok := gv.V.(*RValue)
	return v, ok && v != nil
}

// Load implements [runtime.Location].
func (w *flagWord) Load() (runtime.Value, bool) {
	v, ok := w.value()
	if !ok {
		return nil, false
	}
	return v.flag(), true
}

// Store implements [runtime.Location]. It replaces the variable's value, so
// that copies of it made before keep theirs.
func (w *flagWord) Store(x runtime.Value) bool {
	v, ok := w.value()
	if !ok {
		return false
	}
	return runtime.SetRef(w.ref, &runtime.GoValue{V: v.withFlag(intOf(runtime.Unwrap(x)))})
}

// flag returns the bits a reflect.Value has for v.
func (v *RValue) flag() int64 {
	if !v.IsValid() {
		return 0
	}
	k := v.Kind()
	bits := int64(k)
	if v.ro && v.embedRO {
		bits |= flagEmbedRO
	} else if v.ro {
		bits |= flagStickyRO
	}
	if v.host() && !v.slot {
		bits |= int64(reflect.ValueOf(v.rv).FieldByName("flag").Uint()) & flagRO
	}
	if v.CanAddr() {
		bits |= flagAddr | flagIndir
	}
	switch k {
	case reflect.Pointer, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
	default:
		bits |= flagIndir
	}
	return bits
}

// withFlag returns v with the restrictions that bits describes: without the
// one of an unexported field, or addressable. No other change is possible.
func (v *RValue) withFlag(bits int64) *RValue {
	old := v.flag()
	if (old^bits)&^(flagRO|flagAddr|flagIndir) != 0 || old&flagAddr != 0 && bits&flagAddr == 0 {
		trap("unsafe: cannot change the flags of a reflect.Value from %#x to %#x", old, bits)
	}
	nv := *v
	if old&flagRO != bits&flagRO {
		nv.ro = bits&flagRO != 0
		nv.embedRO = bits&flagRO == flagEmbedRO
		if nv.host() && !nv.slot && !nv.rv.CanInterface() && !nv.ro {
			// the field of a type that is compiled in: scripts get what it
			// says, and never the use of what it refers to
			data, ok := plainData(nv.rv)
			if !ok {
				trap("unsafe: cannot lift the restriction on an unexported field of type %s", nv.rv.Type().String())
			}
			nv.rv = data
		}
	}
	if bits&flagAddr == 0 || old&flagAddr != 0 {
		return &nv
	}
	if nv.host() && !nv.slot {
		if !nv.rv.CanInterface() {
			trap("unsafe: cannot make an unexported field of type %s addressable", nv.rv.Type().String())
		}
		at := reflect.New(nv.rv.Type()).Elem()
		at.Set(nv.rv)
		nv.rv = at
		return &nv
	}
	x := v.get()
	if nv.td == nil {
		nv.td = typeOfValue(v.e, x)
	}
	nv.ref = &runtime.Cell{Elem: runtime.Copy(x), Typ: nv.td}
	return &nv
}

// plainData returns a copy of rv, which may come from an unexported field,
// when rv is made of numbers, strings and bools only, or is a zero value.
func plainData(rv reflect.Value) (reflect.Value, bool) {
	out := reflect.New(rv.Type()).Elem()
	if rv.IsZero() {
		return out, true
	}
	switch k := rv.Kind(); {
	case k == reflect.Bool:
		out.SetBool(rv.Bool())
	case rv.CanInt():
		out.SetInt(rv.Int())
	case rv.CanUint():
		out.SetUint(rv.Uint())
	case rv.CanFloat():
		out.SetFloat(rv.Float())
	case rv.CanComplex():
		out.SetComplex(rv.Complex())
	case k == reflect.String:
		out.SetString(rv.String())
	case k == reflect.Slice, k == reflect.Array:
		if k == reflect.Slice {
			out.Set(reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len()))
		}
		for i := range rv.Len() {
			e, ok := plainData(rv.Index(i))
			if !ok {
				return reflect.Value{}, false
			}
			out.Index(i).Set(e)
		}
	default:
		return reflect.Value{}, false
	}
	return out, true
}
