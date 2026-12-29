package hostbridge

import (
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// IntUnary applies op to a boxed integer of a host type such as
// fs.FileMode, at the width of the type.
func IntUnary(x runtime.Value, op func(uint64) uint64) (runtime.Value, bool) {
	gv, ok := x.(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	rv := reflect.ValueOf(gv.V)
	out := reflect.New(reflect.TypeOf(gv.V)).Elem()
	switch {
	case rv.CanInt():
		bits := 64 - rv.Type().Bits()
		out.SetInt(int64(op(uint64(rv.Int()))) << bits >> bits)
	case rv.CanUint():
		bits := 64 - rv.Type().Bits()
		out.SetUint(op(rv.Uint()) << bits >> bits)
	default:
		return nil, false
	}
	return &runtime.GoValue{V: out.Interface()}, true
}

// Shift shifts x, a host integer such as a time.Month or a reflect.Kind,
// at the width of its type.
func Shift(x runtime.Value, count uint64, left bool) (runtime.Value, bool) {
	rv, ok := hostInt(x)
	if !ok {
		return nil, false
	}
	out := reflect.New(rv.Type()).Elem()
	bits := 64 - rv.Type().Bits()
	switch {
	case rv.CanInt() && left:
		out.SetInt(rv.Int() << count << bits >> bits)
	case rv.CanInt():
		out.SetInt(rv.Int() >> count)
	case left:
		out.SetUint(rv.Uint() << count << bits >> bits)
	default:
		out.SetUint(rv.Uint() >> count)
	}
	return GoValueOf(out), true
}

// IntLimit is the count of a range over the host integer x.
func IntLimit(x runtime.Value) (reflect.Value, int, bool) {
	rv, ok := hostInt(x)
	if !ok {
		return rv, 0, false
	}
	if rv.CanInt() {
		return rv, int(rv.Int()), true
	}
	return rv, int(rv.Uint()), true
}

// IntOfType is i as an integer of the type of like.
func IntOfType(like reflect.Value, i int) runtime.Value {
	return GoValueOf(reflect.ValueOf(i).Convert(like.Type()))
}

func hostInt(x runtime.Value) (reflect.Value, bool) {
	if gv, ok := x.(*runtime.GoValue); ok {
		x = gv.V
	}
	rv := reflect.ValueOf(x)
	return rv, rv.IsValid() && (rv.CanInt() || rv.CanUint())
}
