package runtime

import (
	"math"
	"reflect"
)

// NamedScalar returns the type of x when x is a bare or boxed host value of a
// defined number, string or bool type, such as a time.Duration.
func NamedScalar(x Value) (reflect.Type, bool) {
	if gv, ok := x.(*GoValue); ok {
		x = gv.V
	}
	rt := reflect.TypeOf(x)
	if rt == nil || rt.PkgPath() == "" {
		return nil, false
	}
	switch k := rt.Kind(); {
	case k == reflect.Bool || k == reflect.String, reflect.Int <= k && k <= reflect.Float64:
		return rt, true
	}
	return nil, false
}

// PlainScalar returns the script value of the same number, string or bool as
// x, a value [NamedScalar] accepts, and any other x as it is.
func PlainScalar(x Value) Value {
	if _, ok := NamedScalar(x); !ok {
		return x
	}
	if gv, ok := x.(*GoValue); ok {
		x = gv.V
	}
	rv := reflect.ValueOf(x)
	switch {
	case rv.CanInt():
		return rv.Int()
	case rv.CanUint():
		if u := rv.Uint(); u > math.MaxInt64 {
			return &GoValue{V: u}
		}
		return int64(rv.Uint())
	case rv.CanFloat():
		return rv.Float()
	case rv.Kind() == reflect.String:
		return rv.String()
	}
	return rv.Bool()
}

// LikeNamedScalar returns the scalar x in the form of old, a value
// [NamedScalar] accepts. ok is false when the two are of different kinds.
func LikeNamedScalar(old, x Value) (v Value, ok bool) {
	rt, ok := NamedScalar(old)
	if !ok {
		return nil, false
	}
	x = PlainScalar(Unwrap(x))
	if u, isConst := x.(*UConst); isConst {
		n, err := UConstNative(u)
		if err != nil {
			return nil, false
		}
		x = n
	}
	if gv, isBox := x.(*GoValue); isBox {
		x = gv.V
	}
	rv := reflect.ValueOf(x)
	if !rv.IsValid() || !rv.CanConvert(rt) || (rv.Kind() == reflect.String) != (rt.Kind() == reflect.String) {
		return nil, false
	}
	x = rv.Convert(rt).Interface()
	if _, boxed := old.(*GoValue); boxed {
		x = &GoValue{V: x}
	}
	return x, true
}
