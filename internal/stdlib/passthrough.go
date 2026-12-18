package stdlib

import (
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// passThroughReflect boxes a script value for a replacement's `any`
// parameter without projecting it for host reflection. Predeclared scalar
// types cross as their real Go types; other script values stay opaque.
// Value semantics still apply: structs and arrays cross as copies, while
// slices, maps, pointers and host objects keep sharing their backing data.
func passThroughReflect(v runtime.Value, pt reflect.Type) (reflect.Value, error) {
	if v == nil || v == runtime.NIL || runtime.IsNilIface(v) {
		return reflect.Zero(pt), nil
	}
	if u, ok := v.(*runtime.UConst); ok {
		x, err := runtime.UConstNative(u)
		if err != nil {
			return reflect.Value{}, err
		}
		if u.Rune {
			if i, ok := x.(int64); ok {
				x = int32(i)
			}
		}
		return passThroughReflect(x, pt)
	}
	if n, ok := v.(*runtime.Named); ok {
		if u, ok := n.V.(*runtime.UConst); ok {
			x, err := runtime.UConstNative(u)
			if err != nil {
				return reflect.Value{}, err
			}
			v = runtime.Tag(n.Typ, x)
		}
	}
	if gv, ok := v.(*runtime.GoValue); ok {
		if gv.V == nil {
			return reflect.Zero(pt), nil
		}
		return reflect.ValueOf(gv.V), nil
	}
	if x, ok := passThroughBasic(v); ok {
		return reflect.ValueOf(x), nil
	}
	return reflect.ValueOf(runtime.Copy(v)), nil
}

// passThroughBasic maps the script representation of a predeclared basic
// value to the Go type a host interface{} should hold. The VM represents
// an int as a bare int64 and sized ints as Named values, so passing the
// representation through unchanged would make a round trip spell int64
// instead of int on the script side.
func passThroughBasic(v runtime.Value) (any, bool) {
	if n, ok := v.(int64); ok {
		return int(n), true
	}
	n, ok := v.(*runtime.Named)
	if !ok || n.Typ == nil || n.Typ.Spec != nil || n.Typ.Pkg != nil {
		return nil, false
	}
	switch n.Typ.Name {
	case "int", "int8", "int16", "int32", "int64", "rune",
		"uint", "uint8", "uint16", "uint32", "uint64", "byte", "uintptr":
		i, ok := n.V.(int64)
		if !ok {
			return nil, false
		}
		return passThroughInt(n.Typ.Name, i)
	case "float32":
		f, ok := n.V.(float64)
		if !ok {
			return nil, false
		}
		return float32(f), true
	}
	return nil, false
}

var passThroughIntTypes = map[string]reflect.Type{
	"int": reflect.TypeOf(int(0)), "int8": reflect.TypeOf(int8(0)),
	"int16": reflect.TypeOf(int16(0)), "int32": reflect.TypeOf(int32(0)),
	"int64": reflect.TypeOf(int64(0)), "rune": reflect.TypeOf(rune(0)),
	"uint": reflect.TypeOf(uint(0)), "uint8": reflect.TypeOf(uint8(0)),
	"uint16": reflect.TypeOf(uint16(0)), "uint32": reflect.TypeOf(uint32(0)),
	"uint64": reflect.TypeOf(uint64(0)), "byte": reflect.TypeOf(byte(0)),
	"uintptr": reflect.TypeOf(uintptr(0)),
}

func passThroughInt(name string, n int64) (any, bool) {
	rt, ok := passThroughIntTypes[name]
	if !ok {
		return nil, false
	}
	return reflect.ValueOf(n).Convert(rt).Interface(), true
}
