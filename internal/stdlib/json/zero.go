package stdjson

import (
	"reflect"
	"slices"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// jsonOmitZero reports whether `,omitzero` drops the field value v
// declared as td: a type with an `IsZero() bool` method answers for
// itself — a pointer receiver counts even when the field is not
// addressable — and every other type compares against its zero value. A
// nil pointer or interface is zero without a call.
func jsonOmitZero(c runtime.MemberShapeCaller, v runtime.Value, td *runtime.TypeDef) bool {
	iface := jsonTypIsIface(td)
	ptr := td != nil && td.Kind == runtime.KindPointer
	if iface || ptr {
		if jsonIsNil(v, td) {
			return true
		}
		if iface && !jsonIfaceRequires(c, td, "IsZero", 0) {
			// the dynamic value's own IsZero is out of reach through an
			// interface that does not declare it.
			return false
		}
		if nt := runtime.NilDeclaredTyp(v); nt != nil && nt.Kind == runtime.KindPointer {
			return true
		}
	}
	if m, ok := runtime.IfaceMember(c, jsonMarshalProbe(v, !iface && !ptr), "IsZero"); ok {
		if r, err := runtime.CallMethod(c, m, nil); err == nil {
			if zero, ok := r.(bool); ok {
				return zero
			}
		}
	}
	if iface || ptr {
		return false
	}
	return jsonIsZero(c, v, td)
}

// jsonIfaceRequires reports whether interface td declares method name,
// itself or through an embedded interface.
func jsonIfaceRequires(c runtime.ExprResolver, td *runtime.TypeDef, name string, depth int) bool {
	if td == nil || depth > 16 {
		return false
	}
	if slices.Contains(td.MReqs, name) {
		return true
	}
	for _, e := range td.IEmbeds {
		if et, err := c.ResolveType(td, e); err == nil && jsonIfaceRequires(c, et, name, depth+1) {
			return true
		}
	}
	return false
}

// jsonIsZero is reflect.Value.IsZero over a script value declared as td:
// structs and arrays are zero when every field and element is, a
// container only when it is nil.
func jsonIsZero(c runtime.MemberShapeCaller, v runtime.Value, td *runtime.TypeDef) bool {
	if jsonIsNil(v, td) {
		return true
	}
	if td != nil && (td.Kind == runtime.KindPointer || jsonTypIsIface(td)) {
		return false
	}
	switch x := v.(type) {
	case *runtime.Named:
		return jsonIsZero(c, x.V, x.Typ)
	case bool, int64, float64, string:
		return jsonZeroScalar(x)
	case *runtime.Struct:
		fts, err := c.FieldTypes(x.Def)
		for i, f := range x.Fields {
			var ft *runtime.TypeDef
			if err == nil && i < len(fts) {
				ft = fts[i]
			}
			if !jsonIsZero(c, f, ft) {
				return false
			}
		}
		return true
	case *runtime.Slice:
		if x.Typ == nil || !stdlib.IsArrayTyp(x.Typ) {
			return false
		}
		et, err := c.ElemOf(x.Typ)
		if err != nil {
			et = nil
		}
		for _, e := range x.Elems() {
			if !jsonIsZero(c, e, et) {
				return false
			}
		}
		return true
	case *runtime.GoValue:
		rv := reflect.ValueOf(x.V)
		if rv.Kind() == reflect.Pointer && !rv.IsNil() {
			// a host struct value lives in a *T box.
			rv = rv.Elem()
		}
		return !rv.IsValid() || rv.IsZero()
	}
	// a host scalar stored bare (time.Duration).
	rv := reflect.ValueOf(v)
	return (rv.CanInt() || rv.CanUint() || rv.CanFloat() || rv.CanComplex()) && rv.IsZero()
}

// jsonZeroScalar reports whether a script scalar is its type's zero.
func jsonZeroScalar(v runtime.Value) bool {
	return v == false || v == int64(0) || v == 0.0 || v == ""
}
