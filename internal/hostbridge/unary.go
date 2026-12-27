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
