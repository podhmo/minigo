package hostbridge

import (
	"math"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// ConstNative materializes a builtin-argument UConst at its default
// type; any other value passes through unchanged. An unmaterializable
// constant is a program failure, so it panics like intOf.
func ConstNative(v runtime.Value) runtime.Value {
	if u, ok := v.(*runtime.UConst); ok {
		nv, err := runtime.UConstNative(u)
		if err != nil {
			panic(&runtime.Panic{Value: &runtime.RuntimeError{Msg: err.Error()}})
		}
		return nv
	}
	return v
}

// ConstAtWidth materializes a Named value's still-constant payload at
// its declared type, when the caller can run the VM-side conversion —
// display and fmtArg share it so a UConst never spills its untyped
// reading into output. ok is false when x holds no UConst, the caller
// can't materialize, or the conversion fails.
func ConstAtWidth(mc runtime.ConstMaterializer, x *runtime.Named) (runtime.Value, bool) {
	u, ok := x.V.(*runtime.UConst)
	if !ok {
		return nil, false
	}
	if mc == nil {
		return nil, false
	}
	mv, err := mc.MaterializeConstErr(u, x.Typ)
	if err != nil {
		return nil, false
	}
	return mv, true
}

// MakeHostType is make(T, n, cap) of a bound host slice or map type
// (net.IP, url.Values). ok is false for any other type.
func MakeHostType(td *runtime.TypeDef, args []runtime.Value) (runtime.Value, bool) {
	if td.HostNew == nil {
		return nil, false
	}
	rt := runtime.HostType(td)
	if rt == nil {
		return nil, false
	}
	switch rt.Kind() {
	case reflect.Slice:
		n := int64(0)
		if len(args) > 1 {
			n = argSize(runtime.Unwrap(ConstNative(args[1])))
		}
		c := n
		if len(args) > 2 {
			c = argSize(runtime.Unwrap(ConstNative(args[2])))
		}
		if n < 0 || n > math.MaxInt32 {
			panic(runtime.MakeslicePanic("len"))
		}
		if c < n || c > math.MaxInt32 {
			panic(runtime.MakeslicePanic("cap"))
		}
		return runtime.Tag(td, &runtime.GoValue{V: reflect.MakeSlice(rt, int(n), int(c)).Interface()}), true
	case reflect.Map:
		return runtime.Tag(td, &runtime.GoValue{V: reflect.MakeMap(rt).Interface()}), true
	}
	return nil, false
}

// argSize reads a make() size argument after constant materialization:
// a native or a defined numeric value still carrying its integer.
func argSize(v any) int64 {
	return Int64Of(v)
}

// IntOf reads a builtin argument's native int value: Named peels,
// UConst materializes at its default type, boxed host scalars unwrap,
// and a defined numeric type still carries its integer value.
func IntOf(v any) int {
	return int(Int64Of(v))
}
