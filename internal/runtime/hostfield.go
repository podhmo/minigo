package runtime

import (
	"math"
	"reflect"
)

// HostField is the field r refers to when its base is a host struct, a
// pointer to one or a script struct that embeds one, else the zero Value.
func HostField(r *FieldRef) reflect.Value {
	base := Unwrap(r.Base)
	for range 100 { // a pointer chain may be cyclic
		switch b := base.(type) {
		case *GoValue:
			return fieldOfHost(reflect.ValueOf(b.V), r.Name)
		case *Struct:
			return promotedHostField(b, r.Name)
		}
		next, ok := Deref(base)
		if !ok {
			break
		}
		base = Unwrap(next)
	}
	return reflect.Value{}
}

func fieldOfHost(rv reflect.Value, name string) reflect.Value {
	for rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	f, ok := rv.Type().FieldByName(name)
	if !ok {
		return reflect.Value{}
	}
	// the field of a nil embedded pointer has no storage, but a type
	if v, err := rv.FieldByIndexErr(f.Index); err == nil {
		return v
	}
	return reflect.Zero(f.Type)
}

// promotedHostField is the field name that st gets from a host struct
// embedded at any depth. The shallowest one wins.
func promotedHostField(st *Struct, name string) reflect.Value {
	level := []*Struct{st}
	for range 32 { // embedded pointers may be cyclic
		var next []*Struct
		for _, s := range level {
			if s.Def == nil {
				continue
			}
			for _, i := range s.Def.EmbedIdx {
				if i >= len(s.Fields) {
					continue
				}
				if emb := StructOf(s.Fields[i]); emb != nil {
					next = append(next, emb)
				} else if f := HostField(&FieldRef{Base: s.Fields[i], Name: name}); f.IsValid() {
					return f
				}
			}
		}
		if level = next; len(level) == 0 {
			break
		}
	}
	return reflect.Value{}
}

// hostScalar is the field r refers to when that is a number, string or bool
// of a predeclared type in a host struct. Values of these types are the same
// in scripts, so a pointer to one works like a pointer to a script variable.
func (r *FieldRef) hostScalar() (reflect.Value, bool) {
	f := HostField(r)
	if !f.IsValid() || !f.CanSet() || f.Type().PkgPath() != "" {
		return reflect.Value{}, false
	}
	k := f.Kind()
	return f, k == reflect.String || numberSizes[k] != 0
}

func loadHostScalar(f reflect.Value) (Value, bool) {
	var bits uint64
	switch {
	case f.Kind() == reflect.String:
		return f.String(), true
	case f.Kind() == reflect.Bool:
		return f.Bool(), true
	case f.CanInt():
		bits = uint64(f.Int())
	case f.CanUint():
		bits = f.Uint()
	case f.Kind() == reflect.Float32:
		bits = uint64(math.Float32bits(float32(f.Float())))
	default:
		bits = math.Float64bits(f.Float())
	}
	v := NumberOf(f.Kind(), bits)
	if k := f.Kind(); k == reflect.Int || k == reflect.Float64 {
		return v, true
	}
	return Tag(BasicTypedef(f.Type().Name()), v), true
}

func storeHostScalar(f reflect.Value, v Value) bool {
	if f.CanUint() { // the upper half of uint64 is negative in scripts
		if bits, ok := NumberBits(f.Kind(), v); ok {
			f.SetUint(bits)
			return true
		}
		return false
	}
	x, ok := hostScalarOf(v, f.Type())
	if ok {
		f.Set(x)
	}
	return ok
}
