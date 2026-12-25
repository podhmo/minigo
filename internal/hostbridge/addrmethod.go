package hostbridge

import "reflect"

// AddrMethod is the pointer-receiver method name of the host type rt bound
// to a variable that stores its value outside addressable host memory: the
// returned func loads the current value into a fresh *rt, calls the method
// on it and stores the pointee back — also when the method panics, which
// keeps what it already wrote. ok is false when *rt has no such method.
func AddrMethod(rt reflect.Type, name string, load func(dst reflect.Value), store func(reflect.Value)) (fn reflect.Value, m reflect.Method, ok bool) {
	m, ok = reflect.PointerTo(rt).MethodByName(name)
	if !ok {
		return reflect.Value{}, m, false
	}
	ft := reflect.Zero(reflect.PointerTo(rt)).Method(m.Index).Type()
	return reflect.MakeFunc(ft, func(in []reflect.Value) []reflect.Value {
		pv := reflect.New(rt)
		load(pv.Elem())
		defer func() { store(pv.Elem()) }()
		if ft.IsVariadic() {
			return pv.Method(m.Index).CallSlice(in)
		}
		return pv.Method(m.Index).Call(in)
	}), m, true
}

// HostRefView is the host value whose reflect method set answers for x,
// or for &x when ptr: a type boxed by value (json.RawMessage, time.Time)
// gains its pointer-receiver methods there, a box that already holds a
// pointer reads the same either way.
func HostRefView(x any, ptr bool) any {
	if !ptr || x == nil {
		return x
	}
	rt := reflect.TypeOf(x)
	if rt.Kind() == reflect.Pointer {
		return x
	}
	return reflect.Zero(reflect.PointerTo(rt)).Interface()
}
