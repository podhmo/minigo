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
	f, _, _ := findPromotedHostField(st, name)
	return f
}

// findPromotedHostField is [promotedHostField] that also returns the embedded
// host struct or the pointer to one, when a pointer has to be followed on the
// way from st to the field, and nil otherwise. isNil reports a nil embedded
// pointer among those that were looked at.
func findPromotedHostField(st *Struct, name string) (f reflect.Value, via Value, isNil bool) {
	type embedded struct {
		st  *Struct
		ptr bool // reached through a pointer
	}
	level := []embedded{{st, false}}
	for range 32 { // embedded pointers may be cyclic
		var next []embedded
		for _, e := range level {
			if e.st.Def == nil {
				continue
			}
			for _, i := range e.st.Def.EmbedIdx {
				if i >= len(e.st.Fields) {
					continue
				}
				slot := e.st.Fields[i]
				if emb := StructOf(slot); emb != nil {
					_, inline := Unwrap(slot).(*Struct)
					next = append(next, embedded{emb, e.ptr || !inline})
					continue
				}
				f := HostField(&FieldRef{Base: slot, Name: name})
				switch {
				case !f.IsValid():
					switch Unwrap(slot).(type) {
					case nil, Nil, *TypedNil:
						isNil = true
					}
					continue
				case !HostStructTagged(slot):
					return f, slot, false
				case e.ptr:
					return f, &FieldRef{Base: e.st, Name: e.st.Def.Fields[i], Path: NewFieldPath(i)}, false
				}
				return f, nil, false
			}
		}
		if level = next; len(level) == 0 {
			break
		}
	}
	return reflect.Value{}, nil, isNil
}

// PinHostField returns the base of &base.name, where name may be a field of a
// host struct embedded in base. The address follows the embedded pointers when
// it is taken, so that the pointer stays where it is when one of them is
// assigned anew. A nil one panics.
func PinHostField(base Value, name string) Value {
	st := StructOf(base)
	if st == nil {
		return base
	}
	f, via, isNil := findPromotedHostField(st, name)
	if !f.IsValid() && isNil {
		panic(NilDerefPanic())
	}
	if via != nil {
		base = via
	}
	return base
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
