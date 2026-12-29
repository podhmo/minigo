// Package vm is the minigo stack-machine interpreter: it runs the
// [bytecode.Chunk] code produced by [github.com/podhmo/minigo/internal/compile].
//
// The host creates a [VM] with its [Hooks] filled in — the engine services
// the VM needs, such as builtins and lazy materialization of package
// members. [VM.Call] invokes a function-like value and is the error
// boundary: script panics and traps come back as errors. A *VM implements
// [runtime.VMCaller], through which host builtins call back into the script.
//
// Each Call runs inside a script process that the `go` statement's
// goroutines share. By default the outermost Call opens the process and
// ends it on return, stopping goroutines still running; to keep one
// process across several Calls, hold it with [VM.EnsureProc] instead.
//
// The process reports a deadlock when all its goroutines are parked with
// nothing left to wake them. Host intrinsics that will call into the
// script later, such as timers, must report the pending callback, or the
// waiting process may be reported as deadlocked.
package vm

import (
	"fmt"
	"go/ast"
	"math"
	"unicode/utf8"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

func isFloat(v runtime.Value) bool {
	_, ok := v.(float64)
	return ok
}

// Convert implements [runtime.VMCaller], for host intrinsics running on
// this VM's goroutine.
func (v *VM) Convert(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	// Going through Call instead costs a goroutineID (runtime.Stack parse)
	// per conversion — measurable for append on numeric slices.
	return v.convert(td, x)
}

// convert implements T(x) — a call on a *TypeDef.
func (v *VM) convert(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	return v.convertFrom(td, x, nil)
}

// intConvert converts an integer variable's value to a predeclared integer
// type, the common case of convertFrom. Everything else is left to it.
func intConvert(td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool) {
	if !runtime.PredeclaredBasic(td) {
		return nil, false
	}
	if n, ok := x.(*runtime.Named); ok {
		if n.Typ == td {
			return nil, false
		}
		x = n.V
	}
	iv, ok := x.(int64)
	if !ok {
		return nil, false
	}
	switch td.Name {
	case "int":
		return iv, true
	case "uint64", "uint", "uintptr":
		if iv < 0 {
			return nil, false // boxed, see convertFrom
		}
		return runtime.Tag(td, iv), true
	case "byte", "uint8":
		return runtime.ByteValue(byte(iv)), true
	case "int64", "int8", "int16", "int32", "rune", "uint16", "uint32":
		return runtime.Tag(td, maskInt(iv, td.Name)), true
	}
	return nil, false
}

// convertFrom converts with the source expression's static typedef
// when the call site knows it (a `var b T` stores a bare *T box — the
// declared type lives on the slot, not the value, so only the static
// type can tell it from a real *T host pointer).
func (v *VM) convertFrom(td *runtime.TypeDef, x runtime.Value, srcTd *runtime.TypeDef) (runtime.Value, error) {
	// an alias IS its target type: `A(3)` with `type A = uint8` is a
	// uint8 (%T, interface identity), and a typed const `const a A`
	// converts the same way.
	if td != nil && td.Kind == runtime.KindAlias {
		if u := v.peelAlias(td); u != nil && u.Kind != runtime.KindAlias {
			td = u
		}
	}
	if r, ok := intConvert(td, x); ok {
		return r, nil
	}
	// nil converts to a typed nil for nilable kinds, NIL for interfaces.
	// Nilability reads through declared chains (`type C B` where B is a
	// slice type takes nil even though C's own kind reads NamedBasic).
	if _, isNil := x.(runtime.Nil); isNil || x == nil {
		utd := td
		k := td.Kind
		if k == runtime.KindNamedBasic || k == runtime.KindAlias {
			if u := v.peelNamed(td); u != nil {
				utd, k = u, u.Kind
			}
		}
		if utd.HostNew != nil {
			k = runtime.NilKind(utd) // net.IP(nil), url.Values(nil)
		}
		switch k {
		case runtime.KindInterface:
			// nil converts to a nil interface of the declared kind —
			// not bare NIL: `(*ET)(nil) == error(nil)` must be false
			// since a typed nil boxed in an interface is non-nil.
			return &runtime.IfaceNil{Typ: utd}, nil
		case runtime.KindSlice, runtime.KindMap, runtime.KindChan, runtime.KindFunc, runtime.KindPointer:
			return &runtime.TypedNil{Typ: td}, nil
		}
		return nil, fmt.Errorf("cannot convert nil to %s", tdName(td))
	}
	// a typed nil converts to another nilable type by re-tagging when the
	// underlying shapes match (Go requires identical underlying types).
	// Declared chains (`type C B`) peel like the untyped-nil path so the
	// result carries the target's canonical zero form.
	if tn, ok := asTypedNil(x); ok {
		k, target := td.Kind, td
		if k == runtime.KindNamedBasic || k == runtime.KindAlias {
			if u := v.peelNamed(td); u != nil {
				k, target = u.Kind, u
			}
		}
		// a named host slice (net.IP) converts by its underlying slice
		// type on either side, like a non-nil value of it.
		if runtime.NilKind(target) == runtime.KindSlice {
			if rt := hostbridge.HostNilType(v.peelNamed(tn.Typ)); rt != nil && rt.Kind() == hostbridge.KindSlice {
				tn = &runtime.TypedNil{Typ: hostbridge.UnnamedSliceTypedef(rt)}
				x = tn
			}
			if k != runtime.KindSlice {
				if !v.convShapeEq(tn.Typ, hostbridge.UnnamedSliceTypedef(runtime.HostType(target))) {
					return nil, fmt.Errorf("cannot convert %s to %s", tdName(tn.Typ), tdName(td))
				}
				return &runtime.TypedNil{Typ: td}, nil
			}
		}
		switch k {
		case runtime.KindPointer:
			// (*[N]T)(nilSlice) is a slice conversion, not a re-tag —
			// convertPointer decides by the target's array length.
			ut := v.peelNamed(tn.Typ)
			if ut != nil && ut.Kind == runtime.KindSlice {
				break
			}
			// a nil unsafe.Pointer converts to any pointer type, and
			// unsafe.Pointer accepts the nil of any pointer type — both
			// directions skip the identical-underlying rule.
			if v.unsafePtrTd(tn.Typ) || v.unsafePtrTd(td) && ut != nil && ut.Kind == runtime.KindPointer {
				return &runtime.TypedNil{Typ: td}, nil
			}
			if tn.Typ != nil && !v.convShapeEq(tn.Typ, td) && !v.nilPointerConvertible(tn.Typ, td) {
				return nil, fmt.Errorf("cannot convert %s to %s", tdName(tn.Typ), tdName(td))
			}
			return &runtime.TypedNil{Typ: td}, nil
		case runtime.KindSlice:
			// [N]T(nilSlice) is a slice-to-array conversion producing
			// the zero array — convertArray decides, not the re-tag.
			if ut := v.peelNamed(tn.Typ); ut != nil && ut.Kind == runtime.KindSlice {
				if _, isArr := v.arrayLen(v.topFrame(), td); isArr {
					break
				}
			}
			if tn.Typ != nil && !v.convShapeEq(tn.Typ, td) && !v.hostElemTwin(v.topFrame(), tn.Typ, td) {
				return nil, fmt.Errorf("cannot convert %s to %s", tdName(tn.Typ), tdName(td))
			}
			return &runtime.TypedNil{Typ: td}, nil
		case runtime.KindMap, runtime.KindChan, runtime.KindFunc:
			if tn.Typ != nil && !v.convShapeEq(tn.Typ, td) {
				return nil, fmt.Errorf("cannot convert %s to %s", tdName(tn.Typ), tdName(td))
			}
			return &runtime.TypedNil{Typ: td}, nil
		case runtime.KindInterface:
			return &runtime.IfaceNil{Typ: tn.Typ}, nil
		}
	}
	if r, ok := hostbridge.HostEnumConv(td, x); ok {
		return r, nil
	}
	// an untyped constant converts by Go's representability rules —
	// int64('a'), float64(1e500)'s overflow, string('a'), complex128(3)
	// all land here.
	if u, ok := x.(*runtime.UConst); ok {
		return v.convertConst(td, u)
	}
	// an interface conversion keeps the dynamic pair: the value
	// satisfies the interface's methods AS its dynamic type —
	// `interface{}(F(3))` stays a main.F, never the unwrapped float64.
	// So does a defined-over-interface target (`type A any`, `type E
	// error`): A(N(1))'s dynamic type is N, and nothing records A.
	if td.Kind == runtime.KindInterface || td.IfaceBase {
		ok, err := v.ifaceSatisfied(td, x)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
		}
		x = ifaceArrayValue(x, true)
		return x, nil
	}
	// a Named value converts through its underlying value — `string(x)` on
	// a named string value works like the underlying conversion; `T(x)`
	// on the same declared type is a no-op. Nested tags peel too — a
	// `type Tsmallv byte` value carries Named{Tsmallv, Named{byte, v}}.
	// A peeled unsigned tag is remembered: float conversions of an
	// unsigned source read the bits as uint64 (float64(uint64(1<<63))
	// is 2^63, not -2^63).
	srcUnsigned := false
	srcUnsafe := false
	peeled := false
	var unsafeBox *runtime.Named
	srcTag := srcTd
	for {
		n, ok := x.(*runtime.Named)
		if !ok {
			break
		}
		peeled = true
		if srcTag == nil {
			// the outermost tag is the source's declared type — a host
			// struct conversion needs it to tell `var b T` (tagged T)
			// from a real *T box a host call returned.
			srcTag = n.Typ
		}
		if v.sameTypeDef(n.Typ, td) {
			return x, nil
		}
		if unsignedName(sizedNameOf(n.Typ)) {
			srcUnsigned = true
		}
		if v.unsafePtrTd(n.Typ) {
			srcUnsafe = true
			// the peeled-away box is the pointer value itself: record
			// it on the mint so the referent stays pinned while this
			// pointer is alive (the payload below roots nothing).
			if unsafeBox == nil {
				unsafeBox = n
			}
		}
		x = n.V
	}
	// a nil unsafe.Pointer still counts as an unsafe source for the
	// uintptr mint — uintptr(u) is 0.
	if tn, isTN := asTypedNil(x); isTN && v.unsafePtrTd(tn.Typ) {
		srcUnsafe = true
	}
	// a bound host slice type (net.IP) converts from a host slice, a
	// script slice or a string without unboxing its source first.
	if r, ok, err := v.hostSliceConv(td, x); ok || err != nil {
		return r, err
	}
	// a host value unboxes so its concrete value converts like a script
	// value of the same shape (a []byte arriving boxed becomes a slice).
	x = hostbridge.UnboxGoValue(x)
	if peeled {
		// a tagged host named string (template.HTML("x")) holds its raw
		// host payload; it converts as the plain string.
		switch x.(type) {
		case int64, float64, string, bool:
		default:
			if rv := hostbridge.RVOf(x); rv.Kind() == hostbridge.KindString && rv.Type() != hostbridge.TypeForOf[string]() {
				x = rv.String()
			}
		}
	}
	if u, ok := x.(*runtime.UConst); ok {
		// a peeled typed constant converts in the constant domain like a
		// direct T(c) — `float64(int64(0))` stays a constant.
		return v.convertConst(td, u)
	}
	switch td.Name {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "byte", "rune", "uintptr":
		var iv int64
		var uv uint64
		switch n := x.(type) {
		case int64:
			iv, uv = n, uint64(n)
		case float64:
			iv, uv = int64(n), uint64(n)
		case string:
			iv = int64([]rune(n)[0]) // int("x") is the first rune's code point
			uv = uint64(iv)
		default:
			// uintptr(unsafePtr) mints the address %p would print —
			// the ref object's own Go address for script refs, the
			// host pointer for a host box. srcUnsafe gates it because
			// gc only allows *T -> uintptr via unsafe.Pointer.
			if srcUnsafe && td.Name == "uintptr" {
				if addr, ok := v.unsafePtrAddr(x, unsafeBox); ok {
					iv, uv = int64(addr), addr
					break
				}
			}
			// a host scalar — boxed (a wide uint64 literal, a reflect
			// result) or raw (time.Duration) — converts by its host
			// kind.
			var ok bool
			iv, uv, ok = hostbridge.HostScalarInts(x)
			if !ok {
				return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), td.Name)
			}
		}
		// an unsigned conversion past MaxInt64 keeps its bits boxed —
		// `uint64(1.6717361816799281e+19)` is 16717361816799281152, and a
		// wrapped int64(-9.2e18) would read it as a negative float when
		// converted back ($GOROOT/test/ken/convert.go's tu64 rows).
		// The overflow check only applies to full-width targets — a
		// narrowing conversion masks first: uint16(-3) is 65533, not
		// uint64(-3).
		if unsignedName(td.Name) {
			switch td.Name {
			case "uint8", "byte":
				uv &= 0xFF
			case "uint16":
				uv &= 0xFFFF
			case "uint32":
				uv &= 0xFFFFFFFF
			}
		}
		if unsignedName(td.Name) && uv > math.MaxInt64 {
			return runtime.Tag(td, &runtime.GoValue{V: uv}), nil
		}
		if runtime.ByteTyp(td) {
			// Keep the conversion's historical int64 domain: direct
			// uint64 conversion of a negative float is architecture-
			// dependent, while the narrowing conversion masks iv.
			return runtime.ByteValue(byte(iv)), nil
		}
		if sizedIntName(td.Name) || td.Name == "int64" {
			// the converted value keeps its declared tag: arithmetic
			// re-wraps to the type's width (-u on uint8 yields 251), %T
			// prints the type name, and unsigned uint64 keeps its
			// domain for %x/%d. `int64(x)` tags too — an explicit
			// conversion declares its type — while bare ints stay
			// untagged (their %T already spells "int").
			return runtime.Tag(td, maskInt(iv, td.Name)), nil
		}
		return maskInt(iv, td.Name), nil
	case "float32":
		if iv, ok := x.(int64); ok && srcUnsigned {
			return runtime.Tag(td, float64(float32(uint64(iv)))), nil
		}
		if f, ok := hostbridge.HostFloat(x); ok {
			return runtime.Tag(td, float64(float32(f))), nil
		}
		switch x.(type) {
		case int64, float64:
			return runtime.Tag(td, float64(float32(toFloat(x)))), nil
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), td.Name)
	case "float64":
		if iv, ok := x.(int64); ok && srcUnsigned {
			return float64(uint64(iv)), nil
		}
		if f, ok := hostbridge.HostFloat(x); ok {
			return f, nil
		}
		switch x.(type) {
		case int64, float64:
			return toFloat(x), nil
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), td.Name)
	case "complex64":
		if cv, ok := convComplex(x); ok {
			return &runtime.GoValue{V: complex64(cv)}, nil
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), td.Name)
	case "complex128":
		if cv, ok := convComplex(x); ok {
			return &runtime.GoValue{V: cv}, nil
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), td.Name)
	case "string":
		switch sx := x.(type) {
		case string:
			return sx, nil
		case *runtime.TypedNil:
			// string([]byte(nil)) / string([]rune(nil)) yields "" — a
			// nilable source that isn't a slice is a convert error.
			if sx.Typ == nil || runtime.NilKind(sx.Typ) == runtime.KindSlice {
				return "", nil
			}
			return nil, fmt.Errorf("cannot convert %s to string", typeNameOf(x))
		case int64:
			return stringFromInt(sx), nil
		case *runtime.Slice:
			// []byte or []rune -> string: the element family decides.
			// An untyped slice (host-produced) reads as bytes.
			fam := byte('b')
			tn := "[]byte"
			if sx.Typ != nil {
				fam = v.elemFamily(v.elemTypedef(v.topFrame(), sx.Typ))
				tn = tdName(sx.Typ)
			}
			switch fam {
			case 'b':
				if bs, ok := sx.Bytes(); ok {
					return string(bs), nil
				}
				bs := make([]byte, 0, len(sx.Elems()))
				for _, e := range sx.Elems() {
					i, ok := runtime.Unwrap(e).(int64)
					if !ok {
						return nil, fmt.Errorf("cannot convert %s to string", tn)
					}
					bs = append(bs, byte(i))
				}
				return string(bs), nil
			case 'r':
				rs := make([]rune, 0, len(sx.Elems()))
				for _, e := range sx.Elems() {
					i, ok := runtime.Unwrap(e).(int64)
					if !ok {
						return nil, fmt.Errorf("cannot convert %s to string", tn)
					}
					rs = append(rs, rune(i))
				}
				return string(rs), nil
			}
			return nil, fmt.Errorf("cannot convert %s to string", tdName(sx.Typ))
		case *runtime.GoValue:
			// a host value of string kind — hostbridge.StructTag from
			// StructField.Tag — converts by its underlying string.
			if rv := hostbridge.RVOf(sx.V); rv.Kind() == hostbridge.KindString {
				return rv.String(), nil
			}
		default:
			// a raw host scalar of integer kind (time.Duration)
			// converts like int64: string(time.Duration(65)) is "A".
			if sx, ok := hostbridge.HostInt64(x); ok {
				return stringFromInt(sx), nil
			}
			// a raw host scalar of string kind (hostbridge.StructTag)
			// converts by its underlying string.
			if rv := hostbridge.RVOf(x); rv.IsValid() && rv.Kind() == hostbridge.KindString {
				return rv.String(), nil
			}
		}
		return nil, fmt.Errorf("cannot convert %s to string", typeNameOf(x))
	case "bool":
		return truthy(x), nil
	}
	if iv, ok := x.(int64); ok && iv < 0 && srcUnsigned {
		// the conversion to the type below must still see the sign bit as a
		// value bit: `type F float64; F(uint64(1<<63))`
		x = runtime.Tag(runtime.BasicTypedef("uint64"), x)
	}
	// a declared name built on another type — an alias `type A = T` or a
	// chain `type C B` — converts through that type first. An alias yields
	// the target's own identity; `type C B` re-wraps in C's identity.
	switch td.Kind {
	case runtime.KindAlias:
		if u := v.peelAlias(td); u != nil && u != td {
			return v.convertFrom(u, x, srcTag)
		}
	case runtime.KindNamedBasic:
		if u := v.peelNamed(td); u != nil && u != td {
			cv, err := v.convertFrom(u, x, srcTag)
			if err != nil {
				return nil, err
			}
			// the inner conversion tags the underlying name — MyI16's
			// int16 — leaving Named{MyI16, Named{int16, v}}; binary ops
			// peel one level and would lose the declared tag. Flatten
			// to the single level the const-materialized form carries.
			if cn, ok := cv.(*runtime.Named); ok && v.sameTypeDef(cn.Typ, u) {
				cv = cn.V
			}
			return runtime.TagShared(td, cv), nil
		}
	}
	switch td.Kind {
	case runtime.KindArray:
		if an, isArr := v.arrayLen(v.topFrame(), td); isArr {
			return v.convertArray(td, x, an)
		}
		return nil, fmt.Errorf("cannot evaluate the array length of %s", tdName(td))
	case runtime.KindSlice:
		if an, isArr := v.arrayLen(v.topFrame(), td); isArr {
			return v.convertArray(td, x, an)
		}
		return v.convertSlice(td, x)
	case runtime.KindMap:
		return v.convertContainer(td, x)
	case runtime.KindChan:
		return v.convertContainer(td, x)
	case runtime.KindPointer:
		return v.convertPointer(td, x, srcUnsafe)
	case runtime.KindStruct:
		return v.convertStruct(td, x, srcTag)
	case runtime.KindFunc:
		if r, ok := v.convertHostFunc(td, x); ok {
			return r, nil
		}
		// generalized inference (Go 1.27): `F(Id)` instantiates the
		// generic function against F's signature first — the inferred
		// binds carry over into the (possibly named) result.
		if xv, ierr := v.inferForFuncTarget(x, td); ierr != nil {
			return nil, ierr
		} else {
			x = xv
		}
		switch x.(type) {
		case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
			// a named func type re-tags so `x.(F)` checks identity
			// and member access sees only F's declared method set —
			// function values carry no swappable tag otherwise. Bound
			// named func types (bufio.SplitFunc) have no Spec but do
			// name a type; anonymous func() shapes stay bare.
			if tagIsNamed(td) {
				return runtime.Tag(td, x), nil
			}
			// converting into an anonymous func type drops the name:
			// `var f func() = sf` has func()'s dynamic type in gc, so a
			// stored value is re-assignable to any signature-equal named
			// func type later.
			if n, ok := x.(*runtime.Named); ok {
				return n.V, nil
			}
			return x, nil // signatures are not modeled
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
	}
	// declared named basic types tag the converted value so its declared
	// identity survives reads (MyInt(5) is MyInt, not int). This point is
	// reached only when the underlying ident did not resolve (no engine
	// hooks or an unbound name) — the declared tag still applies, like
	// every other dynamic fallthrough.
	if td.Kind == runtime.KindNamedBasic {
		if !declaredType(td) {
			return x, nil
		}
		u := x
		if id, ok := td.Anon.(*ast.Ident); ok {
			cv, err := v.convert(&runtime.TypeDef{Kind: runtime.KindNamedBasic, Name: id.Name}, x)
			if err != nil {
				return nil, err
			}
			u = cv
		}
		return runtime.Tag(td, u), nil
	}
	if td.Name != "" {
		return x, nil
	}
	return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
}

// pointeeIsHostType reports whether x's pointee is a host value whose
// concrete type is et's host type — the untagged-source `TL(&loc)`
// case where the declared pointee type still matches.
func (v *VM) pointeeIsHostType(x runtime.Value, et *runtime.TypeDef) bool {
	dv, ok := runtime.Deref(x)
	if !ok {
		return false
	}
	gv, ok := runtime.Unwrap(dv).(*runtime.GoValue)
	if !ok || gv.V == nil {
		return false
	}
	rt := runtime.HostReflectType(et)
	return rt != nil && hostbridge.TypeOf(gv.V) == rt
}

// valueTypedef reads the type tag a value carries, including the type
// preserved on a typed nil. Unlike declaredTag it also answers anonymous
// container tags; callers decide how much identity they need.
func valueTypedef(x runtime.Value) *runtime.TypeDef {
	switch t := x.(type) {
	case *runtime.Named:
		return t.Typ
	case *runtime.Struct:
		return t.Def
	case *runtime.Map:
		return t.Typ
	case *runtime.Slice:
		return t.Typ
	case *runtime.Chan:
		return t.Typ
	case *runtime.TypedNil:
		return t.Typ
	}
	return nil
}

var integerNames = map[string]bool{
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true, "rune": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "byte": true, "uintptr": true,
}

// otherLayout reports whether et is of another kind than the variable at
// ref, among strings, slices, integers, floats, and structs and arrays. It
// leaves out the pairs it cannot tell apart.
func (v *VM) otherLayout(ref runtime.Value, et *runtime.TypeDef) bool {
	const (
		unknown = iota
		str
		slice
		integer
		float
		aggregate // a struct or an array
	)
	src, dst := unknown, unknown
	x, _ := runtime.Deref(ref)
	switch x := runtime.Unwrap(x).(type) {
	case string:
		src = str
	case int64:
		src = integer
	case float64:
		src = float
	case *runtime.Slice:
		src = slice
		if runtime.ArrayTypedef(x.Typ) {
			src = aggregate
		}
	case *runtime.Struct:
		src = aggregate
	}
	ut := v.peelNamed(et)
	switch name := v.underlyingShape(et); {
	case name == "string":
		dst = str
	case name == "float32", name == "float64":
		dst = float
	case integerNames[name]:
		dst = integer
	case ut != nil && ut.Kind == runtime.KindSlice && !runtime.ArrayTypedef(ut):
		dst = slice
	case ut != nil && ut.Kind == runtime.KindStruct && ut.HostNew == nil:
		dst = aggregate
	}
	if ut != nil && runtime.ArrayTypedef(ut) {
		// an array of numbers, over one of numbers stored in another way
		if from, to := v.numberFormat(valueTypedef(x)), v.numberFormat(et); from != 0 && to != 0 && from != to {
			return true
		}
	}
	if src == unknown || dst == unknown || dst == aggregate && src > slice {
		return false
	}
	return src != dst
}

// numberFormat identifies how the numbers are stored that td, a number type
// or possibly nested arrays of one, is made of. It is 0 for other types.
func (v *VM) numberFormat(td *runtime.TypeDef) int {
	for td != nil && runtime.ArrayTypedef(v.peelNamed(td)) {
		et, err := v.H.ElemOf(v.peelNamed(td))
		if err != nil {
			return 0
		}
		td = et
	}
	if td == nil {
		return 0
	}
	switch v.underlyingShape(td) {
	case "uint8", "byte":
		return 1
	case "int8":
		return 2
	case "uint16":
		return 3
	case "int16":
		return 4
	case "uint32":
		return 5
	case "int32", "rune":
		return 6
	case "int", "int64", "uint", "uint64", "uintptr":
		return 7
	case "float32":
		return 8
	case "float64":
		return 9
	case "bool":
		return 10
	}
	return 0
}

// numberView returns the pointer to the number of type et whose bytes start
// at the number, or the array of numbers, that ref points to:
// (*uint32)(unsafe.Pointer(&b[i])). It is nil when ref points to neither, et
// is no number, or the two are stored alike.
func (v *VM) numberView(ref runtime.Value, et *runtime.TypeDef) runtime.Value {
	if v.isArray(et) || v.numberFormat(et) == 0 {
		return nil
	}
	x, ok := runtime.Deref(ref)
	if !ok {
		return nil
	}
	st := v.pointeeTag(ref)
	if a, ok := runtime.Unwrap(x).(*runtime.Slice); ok {
		if !v.isArray(a.Typ) || a.Len() == 0 {
			return nil
		}
		ref, x, st = &runtime.IndexRef{Base: a, Key: int64(0)}, a.Elem(0), v.elemTypedef(v.topFrame(), a.Typ)
	}
	if st == nil {
		st = v.TypeOf(x)
	}
	if st == nil || v.isArray(st) {
		return nil
	}
	if from := v.numberFormat(st); from == 0 || from == v.numberFormat(et) {
		return nil
	}
	if p, ok := runtime.NewNumberPtr(runtime.Unwrap(ref), v.underlyingShape(st), v.underlyingShape(et), et); ok {
		return p
	}
	return nil
}

func (v *VM) isArray(td *runtime.TypeDef) bool {
	return runtime.ArrayTypedef(v.peelNamed(td))
}

// arrayAt returns the pointer to the array of type at that starts at the
// element ref points to: (*[N]T)(unsafe.Pointer(&s[i])). It is nil when ref
// or at is something else.
func (v *VM) arrayAt(ref runtime.Value, at *runtime.TypeDef) (runtime.Value, error) {
	n, isArray := v.arrayLen(v.topFrame(), at)
	r, isElem := runtime.Unwrap(ref).(*runtime.IndexRef)
	if !isArray || !isElem || r.Slice() == nil {
		return nil, nil
	}
	i, isInt := runtime.Unwrap(r.Key).(int64)
	et := v.elemTypedef(v.topFrame(), at)
	el, _ := runtime.Deref(ref)
	if _, nested := runtime.Unwrap(el).(*runtime.Slice); nested || !isInt || et == nil {
		return nil, nil
	}
	if s := r.Slice(); i+n <= s.Cap() {
		return &runtime.Cell{Elem: s.Reslice(i, i+n, i+n, at, true)}, nil
	}
	return nil, fmt.Errorf("cannot convert to *%s: the array goes past the end of what the pointer points into", tdName(at))
}

// leadingField returns the pointer to the field of type et that starts
// where the struct ref points to starts: a struct and its first field have
// the same address. The field can be nested. It is nil when the struct itself can be an et or has no
// such field.
func (v *VM) leadingField(ref runtime.Value, et *runtime.TypeDef) runtime.Value {
	if v.H.FieldTypes == nil {
		return nil
	}
	same := func(td *runtime.TypeDef) bool {
		return td != nil && (v.sameTypeDef(td, et) || td.HostNew == nil && et.HostNew == nil && v.convShapeEq(v.peelNamed(td), v.peelNamed(et)))
	}
	ref = runtime.Unwrap(ref)
	for range 8 {
		x, _ := runtime.Deref(ref)
		st, ok := runtime.Unwrap(x).(*runtime.Struct)
		if !ok || st.Def == nil || same(st.Def) {
			return nil
		}
		fts, err := v.H.FieldTypes(st.Def)
		if err != nil || len(fts) == 0 || len(st.Def.Fields) != len(fts) || len(st.Fields) != len(fts) {
			return nil
		}
		ref = &runtime.FieldRef{Base: ref, Name: st.Def.Fields[0], Path: runtime.NewFieldPath(0)}
		if same(fts[0]) {
			return ref
		}
	}
	return nil
}

// pointeeShapeEq reports whether the value under an untagged pointer
// shares et's underlying shape: the pointee's own typedef compares by
// convShapeEq (`(*S)(&struct{X int}{1})` — a bare literal's anonymous
// def spells differently from `typeNameOf`), falling back to the
// type-spelling compare for scalar pointees that carry no typedef.
func (v *VM) pointeeShapeEq(dv runtime.Value, et *runtime.TypeDef) bool {
	dtd := valueTypedef(dv)
	if dtd != nil {
		if ue, err := v.H.Underlying(et); err == nil && ue != nil && v.convShapeEq(ue, dtd) {
			return true
		}
		if dtd.HostNew == nil && et.HostNew == nil && runtime.SameUnderlying(dtd, et, sigResolver{v}) {
			return true // they differ in struct tags only
		}
	}
	return typeNameOf(dv) == v.underlyingShape(et)
}

// hostFloat reads a value as float64 for float conversions: plain
// int64/float64 pass through, and a boxed host number converts by its
// own kind (uint64 reads unsigned — a wide literal keeps 2^63, not
// the int64 reinterpretation).
// hostEnumConv converts an integer to a bound host enum (hostbridge.Kind,
// parse.NodeType) as the boxed host value its constants carry, so
// `parse.NodeType(1) == parse.NodeAction`. A constant must be
// representable; a variable wraps like Go's conversion.
// hostScalarInts reads a host scalar of integer or float kind into the
// (int64, uint64) pair a numeric conversion needs — a boxed GoValue
// (a wide uint64 literal, a reflect result) and a raw host scalar
// (time.Duration) alike convert by their host kind.
// hostInt64 reads a host value of integer kind, signed or unsigned —
// the integer source a string(i) conversion accepts (floats do not).
// stringFromInt converts an integer code point to a one-rune string,
// range-checked like string(int64) — rune(sx) would truncate before
// string() could see the out-of-range value (issue15039).

// unboxGoValue gives a boxed host value the script value of the same
// shape where one exists, so `[]byte(x)` and `string(x)` see through a
// GoValue carrying []byte, []rune or string — or a named type of those
// kinds (net.IP, template.HTML). Other shapes stay boxed.
// namedBasicElem tags a materialized element with its basic type — a
// slice literal's elements coerce through the element typedef (byte
// elements read as uint8s), so unboxed host slices carry the same tag
// or deep equality / %T see a different element type.
// convertArray implements `[N]T(s)` on array typedefs (Go 1.20): the
// result is a fresh array copying the slice's first N elements — a
// too-short or wrongly-shaped source panics/errors like Go.
func (v *VM) convertArray(td *runtime.TypeDef, x runtime.Value, n int64) (runtime.Value, error) {
	if tn, isNil := asTypedNil(x); isNil {
		if ut := v.peelNamed(tn.Typ); ut != nil && runtime.NilKind(ut) == runtime.KindSlice {
			// a nil slice has length 0 — too short for a non-zero array.
			if n > 0 {
				panic(runtime.SliceToArrayPanic(0, n))
			}
			return runtime.NewSlice(v.zeroElems(v.topFrame(), td, n), td), nil
		}
		return nil, fmt.Errorf("cannot convert %s to %s", tdName(tn.Typ), tdName(td))
	}
	if s, ok := runtime.Unwrap(x).(*runtime.Slice); ok {
		// an array source converts only to the identical array type —
		// slicing out a different length is a slice conversion's job.
		if s.Typ != nil {
			if _, srcIsArr := v.arrayLen(v.topFrame(), s.Typ); srcIsArr && !v.tdShapeEq(s.Typ, td) {
				return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
			}
		}
		if sl := s.Len(); sl < n {
			panic(runtime.SliceToArrayPanic(sl, n))
		}
		if et := v.elemTypedef(v.topFrame(), td); runtime.TypIdenticalStrict(et, runtime.BasicTypedef("byte")) {
			out := make([]byte, n)
			if bs, ok := s.Bytes(); ok {
				copy(out, bs[:n])
			} else {
				for i := int64(0); i < n; i++ {
					b, ok := runtime.ByteOf(s.Elem(i))
					if !ok {
						return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
					}
					out[i] = b
				}
			}
			return runtime.NewByteSlice(out, td), nil
		}
		out := v.zeroElems(v.topFrame(), td, n)
		if s.Virtual() {
			// the elements are all the single zero-size value Zero vends.
			for i := range out {
				out[i] = v.Copy(s.ZeroValue())
			}
		} else {
			for i := int64(0); i < n; i++ {
				out[i] = s.Elem(i)
			}
		}
		return runtime.NewSlice(out, td), nil
	}
	return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
}

// zeroElems fills an array's element slots with the element type's zero.
func (v *VM) zeroElems(f *frame, td *runtime.TypeDef, n int64) []runtime.Value {
	out := make([]runtime.Value, n)
	if et := v.elemTypedef(f, td); et != nil {
		z := v.zeroValue(f, et)
		for i := range out {
			out[i] = z
		}
	}
	return out
}

// convertSlice implements `[]T(x)`: the special string->byte/rune-slice
// conversions plus slice->slice when the underlying shapes are identical
// (element types compare by identity — []int does not convert to
// []MyIntElem, while []uint8 and []byte are the same type).
func (v *VM) convertSlice(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	switch s := x.(type) {
	case string:
		et := v.elemTypedef(v.topFrame(), td)
		switch v.elemFamily(et) {
		case 'b':
			if runtime.TypIdenticalStrict(et, runtime.BasicTypedef("byte")) {
				return runtime.NewByteSlice([]byte(s), td), nil
			}
			el := make([]runtime.Value, 0, len(s))
			// each distinct byte coerces once: the coerced value is an
			// immutable tagged scalar, so equal bytes can share it.
			var tab [256]runtime.Value
			for _, b := range []byte(s) {
				if tab[b] == nil {
					// elements coerce through the declared element type —
					// []byte("x") carries byte-tagged elements like the
					// []byte{...} literal does.
					tab[b] = v.coerce(v.topFrame(), int64(b), et)
				}
				el = append(el, tab[b])
			}
			return runtime.NewSlice(el, td), nil
		case 'r':
			el := make([]runtime.Value, 0, len(s))
			var ascii [utf8.RuneSelf]runtime.Value // shared like the byte table
			for _, r := range s {
				if r >= utf8.RuneSelf {
					el = append(el, v.coerce(v.topFrame(), int64(r), et))
					continue
				}
				if ascii[r] == nil {
					ascii[r] = v.coerce(v.topFrame(), int64(r), et)
				}
				el = append(el, ascii[r])
			}
			return runtime.NewSlice(el, td), nil
		}
		return nil, fmt.Errorf("cannot convert string to %s", tdName(td))
	case *runtime.Slice:
		if an, isArr := v.arrayLen(v.topFrame(), td); isArr {
			// [N]T(s) — slice-to-array conversion copies the first N
			// elements (too-short slices panic like Go's runtime check).
			if sl := s.Len(); sl < an {
				panic(runtime.SliceToArrayPanic(sl, an))
			}
			if s.Virtual() {
				// every element is the single zero-size value Zero vends.
				el := make([]runtime.Value, an)
				for i := range el {
					el[i] = v.Copy(s.ZeroValue())
				}
				return v.copyArray(v.topFrame(), runtime.NewSlice(el, td), td), nil
			}
			return v.copyArray(v.topFrame(), s.Reslice(0, an, an, td, true), td), nil
		}
		if s.Typ != nil && !v.convShapeEq(s.Typ, td) && !v.hostElemTwin(v.topFrame(), s.Typ, td) &&
			!runtime.ConvertibleTo(s.Typ, td, sigResolver{v}) {
			// a host-unboxed slice spells its element bare
			// (`[]*Field`); its kept element identity decides.
			return nil, fmt.Errorf("cannot convert %s to %s", tdName(s.Typ), tdName(td))
		}
		// Go shares the backing array on a conversion: re-tag, no copy.
		// A virtual slice keeps its logical counters, and a host-backed
		// slice keeps the host view so element stores still reach it.
		return runtime.ReheaderSlice(s, td), nil
	}
	return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
}

// pointeeConvertible reports whether a pointer to pt converts to a pointer
// to et: the pointees have identical underlying types.
func (v *VM) pointeeConvertible(pt, et *runtime.TypeDef) bool {
	if v.sameTypeDef(pt, et) {
		return true
	}
	pe, pp := v.peelNamed(et), v.peelNamed(pt)
	if pe == nil || pp == nil || pe.Kind != pp.Kind {
		return false
	}
	// host pointees carry no script-modeled field list — StructFieldsEq
	// on two empty lists is vacuously true, so a host-backed typedef
	// compares by HostType like TypIdentical's host-identity rule.
	if pe.HostNew != nil || pp.HostNew != nil {
		return pe.HostNew != nil && pp.HostNew != nil &&
			(runtime.HostType(pe) == runtime.HostType(pp) || runtime.HostUnderlyingEq(runtime.HostType(pe), runtime.HostType(pp)))
	}
	switch pe.Kind {
	case runtime.KindStruct, runtime.KindChan:
		// convShapeEq looks at neither field types nor a channel's direction
		return runtime.SameUnderlying(pt, et, sigResolver{v})
	}
	return v.convShapeEq(pe, pp)
}

// nilPointerConvertible is [VM.pointeeConvertible] on the pointer types of
// a nil, which has no pointee value to read a type from. A defined pointer
// type (`type P *T`) converts by its own underlying type only.
func (v *VM) nilPointerConvertible(from, to *runtime.TypeDef) bool {
	if from, to := v.peelAlias(from), v.peelAlias(to); from == nil || to == nil || from.Name != "" || to.Name != "" {
		return false
	}
	pf, pt := v.peelNamed(from), v.peelNamed(to)
	if pf == nil || pt == nil || pf.Kind != runtime.KindPointer || pt.Kind != runtime.KindPointer {
		return false
	}
	ef, et := v.elemTypedef(v.topFrame(), pf), v.elemTypedef(v.topFrame(), pt)
	return ef != nil && et != nil && v.pointeeConvertible(ef, et)
}

// convertPointer implements `*T(x)` and `P(x)` on pointer typedefs. A
// pointer in this model is a cell — it carries no swappable type tag, so
// the conversion checks the pointee's declared shape when one is known
// and passes the pointer itself through.
func (v *VM) convertPointer(td *runtime.TypeDef, x runtime.Value, srcUnsafe bool) (runtime.Value, error) {
	if tn, isNil := asTypedNil(x); isNil {
		// (*[N]T)(nilSlice) — a nil slice converts to a nil array
		// pointer only when N == 0; a larger array conversion panics
		// on the missing backing store like Go.
		if ut := v.peelNamed(tn.Typ); ut != nil && ut.Kind == runtime.KindSlice {
			if et := v.elemTypedef(v.topFrame(), td); et != nil {
				if an, isArr := v.arrayLen(v.topFrame(), et); isArr {
					if an == 0 {
						return &runtime.TypedNil{Typ: td}, nil
					}
					panic(runtime.SliceToArrayPanic(0, an))
				}
			}
		}
	}
	if s, isSlice := runtime.Unwrap(x).(*runtime.Slice); isSlice {
		// (*[N]T)(s) — slice-to-array-pointer conversion shares the
		// slice's backing array (too-short slices panic like Go's).
		if et := v.elemTypedef(v.topFrame(), td); et != nil {
			if an, isArr := v.arrayLen(v.topFrame(), et); isArr {
				if sl := s.Len(); sl < an {
					panic(runtime.SliceToArrayPanic(sl, an))
				}
				if s.Virtual() {
					// zero-size elements share one address in Go too — a
					// materialized view of the single value reads the same.
					el := make([]runtime.Value, an)
					for i := range el {
						el[i] = v.Copy(s.ZeroValue())
					}
					return &runtime.Cell{Elem: runtime.NewSlice(el, et)}, nil
				}
				return &runtime.Cell{Elem: s.Reslice(0, an, an, et, true)}, nil
			}
		}
	}
	if v.unsafePtrTd(td) {
		// unsafe.Pointer(x) converts from any pointer: a script ref
		// dereferences, a host pointer arrives as a GoValue box, and an
		// engine-internal handle IS a pointer. The Named tag carries the
		// unsafe.Pointer identity while the payload keeps write-through.
		// uintptr -> unsafe.Pointer cannot mint a ref from an integer;
		// it mints an address-valued pointer instead — the integer IS
		// the pointer's bits (abi.NoEscape relies on the round trip;
		// dereferencing it is UB in gc too and traps here).
		if !v.unsafePtrLike(x) {
			switch n := runtime.Unwrap(x).(type) {
			case int64, uint64:
				u, _ := n.(int64)
				if uv, ok := n.(uint64); ok {
					u = int64(uv)
				}
				if u == 0 {
					// unsafe.Pointer(uintptr(0)) is the nil pointer:
					// `p == nil` holds and uintptr(p) round-trips 0.
					return &runtime.TypedNil{Typ: td}, nil
				}
				box := runtime.Tag(td, x)
				v.unsafePtrRoot(box)
				return box, nil
			}
			return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
		}
		box := runtime.Tag(td, x)
		v.unsafePtrRoot(box)
		return box, nil
	}
	if !srcUnsafe && v.hostPtrConv(td, x) {
		// a host pointer (time.UTC) converts to a pointer type whose
		// pointee is that host type — `type timeLocation
		// *time.Location` in log/slog, or back to *time.Location.
		// The box carries no pointee tag to check or re-tag, so only
		// a declared target — the pointer type itself, or a declared
		// pointee like `(*MyBuf)(p)` — needs the Named wrap.
		if tagIsNamed(td) {
			return runtime.Tag(td, x), nil
		}
		if v.H.ElemOf != nil {
			if et, err := v.H.ElemOf(td); err == nil && declaredType(et) {
				return runtime.Tag(td, x), nil
			}
		}
		if n, ok := x.(*runtime.Named); ok {
			return n.V, nil
		}
		return x, nil
	}
	if !isScriptRef(x) && srcUnsafe {
		// an address-valued pointer (uintptr -> unsafe.Pointer): revive
		// the referent the mint recorded, like gc dereferencing a still-
		// valid address. Only an integer payload addresses the table —
		// a host pointer box is already the pointer, not an address.
		// An unrecorded integer stays a dead pointer.
		var addr uint64
		isInt := true
		switch n := runtime.Unwrap(x).(type) {
		case int64:
			addr = uint64(n)
		case uint64:
			addr = n
		default:
			isInt = false
		}
		if isInt {
			if ref, ok := v.reviveUnsafePtr(addr); ok {
				x = ref
			}
		}
	}
	if np, ok := runtime.NumberPtrOf(x); ok && srcUnsafe {
		x = np.Origin()
	}
	if !isScriptRef(x) && !(srcUnsafe && hostPtrBox(x)) {
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
	}
	if srcUnsafe && v.H.ElemOf != nil {
		// the pointer keeps reading the variable as the type it has, so a
		// T it could never be is refused here rather than read wrongly.
		et, err := v.H.ElemOf(v.peelNamed(td))
		if err == nil && et != nil {
			if ref := v.leadingField(x, et); ref != nil {
				x = ref
			}
		}
		if err == nil && et != nil {
			if p := v.numberView(x, et); p != nil {
				return runtime.Tag(td, p), nil
			}
		}
		if err == nil && et != nil && v.otherLayout(x, et) {
			dv, _ := runtime.Deref(x)
			return nil, fmt.Errorf("cannot keep a pointer to %s as %s: only a direct read like *(%s)(p) can look at it as another type", typeNameOf(dv), tdName(td), tdName(td))
		} else if err == nil && et != nil {
			if arr, err := v.arrayAt(x, et); arr != nil || err != nil {
				return arr, err
			}
		}
	}
	var ptag *runtime.TypeDef
	// an unsafe.Pointer source converts to any *T — Go exempts it from
	// the identical-pointee rule, so the gate below is skipped.
	if v.H.ElemOf != nil && !srcUnsafe {
		if pt := v.pointeeTag(x); pt == nil {
			// the source's pointee has no declared tag — a bare
			// `&x` cell or an untagged host box. gc still requires
			// identical underlying pointee types, so converting to a
			// pointer whose pointee is a declared type is only legal
			// when the pointee is a host value of that type (`TL(&loc)`
			// on an untagged host struct), or its underlying shape is
			// the target's (`(*SV)(&s)` — an untagged cell keeps no
			// declared tag, so the string under it still matches
			// `type SV string`'s underlying).
			if et, err := v.H.ElemOf(v.peelNamed(td)); err == nil && declaredType(et) {
				dv, _ := runtime.Deref(x)
				if rt, ok := runtime.NamedScalar(dv); ok {
					// a bare time.Duration has the shape of an int64
					dv = runtime.Tag(v.builtinTypedef(rt.Kind().String()), runtime.PlainScalar(dv))
				}
				if !v.pointeeIsHostType(x, et) && !v.pointeeShapeEq(dv, et) {
					return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
				}
			}
		} else {
			ptag = pt
			if et, err := v.H.ElemOf(v.peelNamed(td)); err == nil && et != nil && !v.pointeeConvertible(pt, et) {
				return nil, fmt.Errorf("cannot convert *%s to %s", tdName(pt), tdName(td))
			}
		}
	}
	// a declared pointer type re-tags so `x.(P)` checks identity and
	// member access sees only P's declared method set — a bare cell's
	// dynamic type stays the anonymous *Elem. An anonymous *Declared
	// (`(*T)(p)` on a declared T) wraps too: the pointer type is unnamed,
	// but the value must keep T's declared identity so interface checks
	// and method dispatch see the pointee's method set. So does an
	// anonymous pointer whose pointee type the conversion actually
	// changes (`(*uint)(&w)` on `var w uval`): without the tag the
	// result still reads as *uval and the assign site rejects it.
	if td.Spec != nil {
		return runtime.Tag(td, x), nil
	}
	if v.H.ElemOf != nil {
		if ptag == nil {
			// `d := 3 * time.Second` holds a bare time.Duration
			if dv, ok := runtime.Deref(x); ok {
				if _, ok := runtime.NamedScalar(dv); ok {
					return runtime.Tag(td, x), nil
				}
			}
			if srcUnsafe {
				ptag = v.pointeeTag(x)
			}
		}
		et, err := v.H.ElemOf(td)
		if err == nil && et != nil && ptag != nil && v.sameTypeDef(ptag, et) {
			// the pointer that &x gives, which is another interface value
			// and map key once it has a tag
			if _, tagged := x.(*runtime.Named); !tagged {
				return x, nil
			}
		}
		if err == nil && et != nil &&
			(declaredType(et) || (ptag != nil && !v.sameTypeDef(ptag, et) && !v.sameTypeDef(ptag, v.peelAlias(et)))) {
			return runtime.Tag(td, x), nil
		}
	}
	return x, nil
}

// coerce applies a declared type `td` to the value being bound: NIL picks
// up the type's zero value (var x T), a TypedNil crossing into an
// interface-typed slot boxes as an IfaceNil (var x any = (*int)(nil)),
// and `var x T = v` runs an assignability check — a value of a different
// named type or a mismatched basic family traps, like Go's type checker.
// Declared named basic types tag the result as *runtime.Named so the
// declared identity survives reads.
func (v *VM) coerce(f *frame, x runtime.Value, td *runtime.TypeDef) runtime.Value {
	return v.coerceStore(f, x, td, true)
}

// coerceStore is coerce, which copies x first like an assignment does when
// copyFirst is set. The call binder has copied the arguments it binds.
func (v *VM) coerceStore(f *frame, x runtime.Value, td *runtime.TypeDef, copyFirst bool) runtime.Value {
	if storedAsIs(x, td) {
		return x
	}
	// a slot store copies like a Go assignment: `key{mark: p.mark}` must
	// not alias p.mark through the literal's field slot.
	if copyFirst {
		x = valueCopy(x)
	}
	if td == nil {
		return x
	}
	// a HostNew slot stores a pointer-shaped host box whose DECLARED
	// type is the struct itself — assignment copies the struct like gc:
	// `var b bytes.Buffer = a` must not alias a's box. Pointer-typed
	// targets keep sharing (`var p *bytes.Buffer` binds a cell).
	// A value already carrying a HostNew struct tag was just snapshotted
	// by valueCopy (runtime.Copy's Named branch) — cloning again would
	// only snapshot the snapshot; the call still matters for a box with
	// no tag of its own (a host function's return bound to a declared
	// slot). A declared-over-host target (`type MyBuf bytes.Buffer`)
	// peels to the host struct for the same check — its own typedef
	// carries no HostNew, but `other := mb` must still copy.
	ut := v.peelNamed(td)
	if ut == nil {
		ut = td
	}
	if ut.Kind == runtime.KindStruct && ut.HostNew != nil && !hostNewStructTagged(x) {
		x = hostStructCopy(x)
	}
	if td.Kind == runtime.KindAlias {
		// aliases peel one hop at a time so each intermediate named type
		// keeps its own coerce (a Named value must land on its declared
		// type — `type A = Str` binds a Str-tagged value).
		if u := v.peelAlias(td); u != td {
			return v.coerceStore(f, x, u, false)
		}
	}
	if _, isNil := x.(runtime.Nil); isNil {
		return v.zeroValue(f, td)
	}
	if td.Kind == runtime.KindInterface || td.IfaceBase {
		// an untyped constant binds an interface at its default type —
		// `var a any = 'a'` holds a rune, not the lazy constant.
		x = v.materialize(f, x)
		if tn, ok := x.(*runtime.TypedNil); ok {
			// boxing a typed nil still checks the method set: (*int)(nil)
			// cannot bind an interface that requires methods.
			if !v.satisfiesIface(f, td, x) {
				f.trap("cannot use %s as %s", typeNameOf(x), tdName(td))
			}
			return &runtime.IfaceNil{Typ: tn.Typ}
		}
		if isIfaceNilValue(x) {
			// a nil interface value binds any interface slot — its
			// (empty) method set never gates the assignment.
			return x
		}
		if !v.satisfiesIface(f, td, x) {
			f.trap("cannot use %s as %s", typeNameOf(x), tdName(td))
		}
		x = ifaceArrayValue(x, false)
		return x
	}
	// generalized inference (Go 1.27): a generic function bound to a
	// func-typed slot — assignment, composite element, call argument or
	// channel send — infers its unbound type parameters from the target
	// signature. `var h func(int) int = Id` instantiates Id[int].
	xv, err := v.inferForFuncTarget(x, td)
	if err != nil {
		f.trapErr(err)
	}
	return v.coerceConcrete(f, xv, td)
}

// storedAsIs reports whether x is a scalar already in the form a slot
// declared as td holds, so that the store has nothing to copy, convert or
// tag: a bare value of the predeclared type that spells it, or a value
// tagged with td itself.
func storedAsIs(x runtime.Value, td *runtime.TypeDef) bool {
	if td == nil {
		return false
	}
	switch x := x.(type) {
	case int64:
		return td.Name == "int" && runtime.PredeclaredBasic(td)
	case string:
		return td.Name == "string" && runtime.PredeclaredBasic(td)
	case bool:
		return td.Name == "bool" && runtime.PredeclaredBasic(td)
	case float64:
		return td.Name == "float64" && runtime.PredeclaredBasic(td)
	case *runtime.Named:
		if x.Typ != td || td.Kind != runtime.KindNamedBasic || td.IfaceBase || td.HostNew != nil || td.HostScalar != nil {
			return false
		}
		switch x.V.(type) {
		case int64, string, bool, float64:
			return true
		}
	}
	return false
}

// ifaceArrayValue stores a named array in an interface in the same shape
// a stamped array value carries: the outer Named wrapper is only one way
// the declared tag arrives, while interface identity and equality read the
// array header's typedef. copyFirst is true for an explicit conversion;
// assignments already pass through valueCopy, so they only re-tag the
// snapshot valueCopy made.
func ifaceArrayValue(x runtime.Value, copyFirst bool) runtime.Value {
	n, ok := x.(*runtime.Named)
	if !ok || !runtime.ArrayTypedef(n.Typ) {
		return x
	}
	cv := n
	if copyFirst {
		var ok bool
		cv, ok = runtime.Copy(x).(*runtime.Named)
		if !ok {
			return x
		}
	}
	s, ok := runtime.Unwrap(cv.V).(*runtime.Slice)
	if !ok {
		return x
	}
	c := *s
	c.Typ = n.Typ
	return &c
}

// coerceConcrete applies td to a non-nil x under a non-interface target.
// A Named value keeps its identity only for the identical declared type
// (Go: named-to-named needs a conversion); GoValues pass unchecked at the
// host boundary; a TypedNil re-tags when the underlying shape matches.
// convComplex reads a value into the complex domain for a conversion:
// ints and floats promote to complex128, boxed complex values pass.

func (v *VM) coerceConcrete(f *frame, x runtime.Value, td *runtime.TypeDef) runtime.Value {
	if u, ok := x.(*runtime.UConst); ok && td.HostNew != nil && td.Kind == runtime.KindNamedBasic {
		// a bound host enum (hostbridge.Kind, parse.NodeType) holds the
		// boxed host value its constants and host results carry, so
		// `var k hostbridge.Kind = 2` compares equal to hostbridge.KindInt.
		if hv := td.HostNew(); hostbridge.HostNamedInt(hv) {
			if r, ok := hostbridge.ConstToHostInt(u, hostbridge.TypeOf(hv)); ok {
				return r
			}
		}
	}
	if u, ok := x.(*runtime.UConst); ok {
		if utd := v.peelNamed(td); utd != nil && basicNameOf(utd) != "" {
			// a constant converts straight to the declared basic type:
			// `var r MyRune = 'a'`, `var i int8 = 300`'s overflow trap.
			return v.materializeConst(f, u, td)
		}
		// other targets take the default type, then assign normally.
		x = v.materialize(f, x)
	}
	if n, ok := x.(*runtime.Named); ok {
		// a Named value keeps its identity only for the identical declared
		// type — aliases count (they ARE the type), `type A B` chains do
		// not (Go: named-to-named needs a conversion).
		if v.sameTypeDef(n.Typ, td) || v.sameTypeDef(n.Typ, v.peelAlias(td)) {
			if u, ok := n.V.(*runtime.UConst); ok {
				// a typed constant materializes at the storage
				// boundary — `a[i] = uint8(c)` stores a concrete
				// uint8 so value readers (string([]byte), copy,
				// map keys) see plain values.
				return v.materializeConst(f, u, td)
			}
			return x
		}
		// identical underlying types assign when at least one side is
		// unnamed — `type Number *Number`'s `*x` (Number) binds a
		// *Number parameter, and `map[string]int(m)`'s anonymous
		// conversion result rebinds a named slot, taking its declared
		// tag. Named-to-named still needs a conversion.
		if v.tdShapeEq(n.Typ, td) {
			if !tagIsNamed(td) {
				// an anonymous func target drops the name — gc's
				// dynamic type of `var f func() = sf` is func(), not
				// bufio.SplitFunc — so the bare payload rebinds to
				// any signature-equal named func type later.
				switch n.V.(type) {
				case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
					return n.V
				case *runtime.Map, *runtime.Chan:
					return stampContainerTyp(n.V, td)
				case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
					if et, err := v.H.ElemOf(td); err == nil && et != nil && tagIsNamed(n.Typ) {
						pt := v.pointeeTag(n.V)
						if pt == nil {
							if x, ok := runtime.Deref(n.V); ok {
								pt = v.TypeOf(x)
							}
						}
						if pt != nil && !v.sameTypeDef(pt, et) {
							return runtime.Tag(td, n.V) // a converted pointer
						}
						return n.V
					}
				}
				if s, ok := runtime.Unwrap(n.V).(*runtime.Slice); ok &&
					runtime.ArrayTypedef(n.Typ) && runtime.ArrayTypedef(td) {
					return stampContainerTyp(s, td)
				}
				return x
			}
			if !tagIsNamed(n.Typ) {
				return runtime.Tag(td, n.V)
			}
		}
		// a host-produced slice tagged with the target type's twin —
		// a host []fs.DirEntry feeding a source-interpreted io/fs's
		// `[]DirEntry` slot — re-tags to the declared type when the
		// spellings agree: its elements are already script values
		// (each a GoValue box dispatching by reflection). The tag must
		// be host-minted and the target a slice type: a script-declared
		// same-named type is a different type, and stamping a
		// slice-named payload with a struct target is nonsense.
		if s, ok := runtime.Unwrap(n.V).(*runtime.Slice); ok &&
			v.sameTypedef(n.Typ, td) && v.peelNamed(td).Kind == runtime.KindSlice {
			return stampContainerTyp(s, td)
		}
		if r, ok := v.assignHostSlice(x, td); ok {
			return r
		}
		f.trap("cannot use %s as %s", tdName(n.Typ), tdName(td))
	}
	if gv, ok := x.(*runtime.GoValue); ok {
		// a complex value coerces into a complex-typed slot at the slot's
		// width; other host boxes pass through unchecked as before.
		switch gv.V.(type) {
		case complex64, complex128:
			if n := basicNameOf(v.peelNamed(td)); n == "complex64" || n == "complex128" {
				cv, _, _ := asComplex(gv)
				if n == "complex64" {
					x = &runtime.GoValue{V: complex64(cv)}
				} else {
					x = &runtime.GoValue{V: cv}
				}
				if td != nil && declaredType(td) {
					return runtime.Tag(td, x)
				}
			}
		case uint64:
			// a wide uint64 box into an integer slot takes the declared
			// tag like a fitting constant would — `var u uint =
			// 18446744073709551615` is a uint, not a bare uint64.
			if n := basicNameOf(v.peelNamed(td)); sizedIntName(n) {
				return runtime.Tag(td, gv)
			}
		}
		// a host numeric converts to a float/complex slot by value —
		// `var f float64 = 16717361816799281152` keeps its unsigned
		// magnitude instead of binding the GoValue raw. The narrowed
		// float64 flows on through the same rounding and tagging a
		// script float takes.
		if fv, ok := hostbridge.HostFloat(gv); ok {
			switch basicNameOf(v.peelNamed(td)) {
			case "float32", "float64", "complex64", "complex128":
				x = fv
			default:
				return x
			}
		} else {
			if r, ok := v.assignHostBytes(x, td); ok {
				return r
			}
			return x // host boundary: assignability is unknowable
		}
	}
	if tn, ok := x.(*runtime.TypedNil); ok {
		utd0 := v.peelNamed(td)
		if v.sameTypeDef(tn.Typ, td) || v.tdShapeEq(tn.Typ, td) || v.samePointeeAlias(tn.Typ, td) ||
			// A nil carries no payload, so a value tagged with the host
			// twin of the target type — a source-interpreted io/fs's
			// `[]DirEntry` result fed by a host []fs.DirEntry nil —
			// re-tags to the declared type when the spellings agree.
			// Restricted to host-minted twin tags of container targets:
			// a script-declared same-named type stays distinct.
			(v.sameTypedef(tn.Typ, td) && utd0 != nil &&
				(utd0.Kind == runtime.KindSlice || utd0.Kind == runtime.KindMap || utd0.Kind == runtime.KindChan)) ||
			// a host nil []*ast.Ident into go/ast's `[]N` with N=*Ident.
			v.hostElemTwin(f, tn.Typ, td) ||
			// a host nil *ast.FieldList into go/ast's *FieldList.
			v.sameTypedef(tn.Typ, td) {
			return &runtime.TypedNil{Typ: td} // re-tag to the declared type
		}
		if hostbridge.HostNilPtrType(tn.Typ) != nil {
			// a nil host *T whose twin the slot's type cannot be matched
			// to (a renamed import of a bound package that registers no
			// entry for T): bind it as the untyped nil it read as before
			// — the slot's zero — rather than trap on a program gc
			// accepted.
			return v.zeroValue(f, td)
		}
		if r, ok := v.assignHostSlice(x, td); ok {
			return r
		}
		f.trap("cannot use nil %s as %s", tdName(tn.Typ), tdName(td))
	}
	if bn := runtime.BoxedNilTyp(x); bn != nil {
		// an interface holding a typed nil unboxes back to that typed
		// nil on a matching concrete slot — reflect.Call marshals a
		// Zero(*T).Interface() arg into the callee's *T parameter.
		utd0 := v.peelNamed(td)
		if v.sameTypeDef(bn, td) || v.tdShapeEq(bn, td) || v.samePointeeAlias(bn, td) ||
			(v.sameTypedef(bn, td) && utd0 != nil &&
				(utd0.Kind == runtime.KindSlice || utd0.Kind == runtime.KindMap || utd0.Kind == runtime.KindChan)) ||
			v.sameTypedef(bn, td) {
			return &runtime.TypedNil{Typ: td}
		}
	}
	if in, ok := x.(*runtime.IfaceNil); ok {
		// a boxed typed nil still carries its concrete tag: `error(e)`
		// for a nil *E feeds an error-typed slot whenever *E satisfies
		// the interface — the source errors package's `Is(err, target)`
		// param relies on it. ifaceDynKey reads the tag directly.
		if utd0 := v.peelNamed(td); utd0 != nil && utd0.Kind == runtime.KindInterface &&
			v.satisfiesIface(f, utd0, x) {
			return x
		}
		f.trap("cannot use interface value %s as %s", tdName(in.Typ), tdName(td))
	}
	// values carrying a declared tag (a named struct's Def, a stamped
	// container Typ) follow the named-to-named rule like *Named —
	// `var a A = sq` traps even though A shares Sq's storage. The trap
	// fires only when the target is named too: an unnamed target
	// (`var m map[string]int = om`) stays a shape check, and anonymous
	// values carry no tag at all.
	utd := v.peelNamed(td)
	if tag := declaredTag(x); tag != nil {
		if v.sameTypeDef(tag, td) || v.sameTypeDef(tag, v.peelAlias(td)) {
			return x
		}
		// a host-produced slice tagged with the target type's twin —
		// a host []fs.DirEntry feeding a source-interpreted io/fs's
		// `[]DirEntry` slot — re-tags to the declared type when the
		// spellings agree: its elements are already script values
		// (each a GoValue box dispatching by reflection).
		if s, ok := runtime.Unwrap(x).(*runtime.Slice); ok &&
			utd != nil && utd.Kind == runtime.KindSlice && v.sameTypedef(tag, td) {
			return stampContainerTyp(s, td)
		}
		// a named target whose underlying is an interface (`type Token
		// any`) assigns by interface satisfaction below, not by tag —
		// the tag mismatch is only fatal for concrete targets.
		if tagIsNamed(td) && (utd == nil || utd.Kind != runtime.KindInterface) {
			f.trap("cannot use %s as %s", tdName(tag), tdName(td))
		}
	}
	if utd.Kind == runtime.KindPointer && v.H.ElemOf != nil {
		// `var p P = &v` — the pointee's declared type must match the
		// pointer's element type (a named pointer binds only its own
		// pointee type); untyped pointees defer to the shape check.
		if ptag := v.pointeeTag(x); ptag != nil {
			// an alias pointee (`type cache = [256]string`, new(cache))
			// IS its target: peel it, and an unnamed target compares by
			// shape like any other anonymous type.
			pt := v.peelAlias(ptag)
			// array lengths fold to their constant value before identity
			// compares — `[maxNumLit + maxNumDist]int` and `[316]int`
			// are one type (arrayLen is a no-op on non-array typedefs).
			v.arrayLen(f, pt)
			if et, err := v.H.ElemOf(utd); err == nil && et != nil {
				v.arrayLen(f, et)
				if !v.sameTypeDef(ptag, et) && !v.sameTypeDef(ptag, v.peelAlias(et)) &&
					!v.sameTypeDef(pt, v.peelAlias(et)) &&
					(tagIsNamed(pt) || !v.tdShapeEq(pt, et)) {
					f.trap("cannot use %s as %s", "&"+tdName(ptag), tdName(td))
				}
			}
		} else if et, err := v.H.ElemOf(utd); err == nil && et != nil &&
			et.HostNew != nil && x != nil && hostbridge.TypeOf(x) == runtime.HostType(et) {
			// a bound typedef's pointer slot takes the raw native value
			// the intrinsics return — *runtime.Package rides no Cell or
			// GoValue tag for pointeeTag to read, so identity compares on
			// the Go type like the typeAssert path does.
			return x
		}
	}
	if utd.Kind == runtime.KindInterface {
		// `type I2 I` — the declared name's method set is the underlying
		// interface's; check and store unboxed, like a direct I slot.
		if !v.satisfiesIface(f, utd, x) {
			f.trap("cannot use %s as %s", typeNameOf(x), tdName(td))
		}
		return x
	}
	if !v.shapeOK(f, x, utd) {
		// a raw host value of a bound named basic carries no tag the
		// declared-tag check could see — arithmetic on time.Second
		// yields a bare time.Duration, so a declared target of the same
		// name binds it by name (identical types assign in Go).
		if td.Name != "" && typeNameOf(x) == td.Name {
			return runtime.Tag(td, x)
		}
		if r, ok := v.assignHostSlice(x, td); ok {
			return r
		}
		f.trap("cannot use %s as %s", typeNameOf(x), tdName(td))
	}
	// array-typed slots copy on assignment: `var b = a` owns its own
	// backing array, like Go's value semantics for arrays.
	if _, isArr := v.arrayLen(f, utd); isArr {
		if s, ok := x.(*runtime.Slice); ok {
			x = v.copyArray(f, s, utd)
		}
	}
	// an untyped int constant lands already converted: a float slot
	// takes float64(3) so `var f float64 = 3; f / 2` is 1.5, and a
	// sized-int slot wraps like a conversion (`var x int8 = y` keeps
	// the low byte of a non-constant operand). A bare int64 from an
	// int-typed variable converts too — the VM cannot distinguish the
	// two, and a Named int64 traps in the declared-tag check above.
	if iv, ok := runtime.Unwrap(x).(int64); ok && !declaredType(utd) {
		switch n := tdName(utd); n {
		case "float32":
			x = float64(float32(iv))
		case "float64":
			x = float64(iv)
		case "complex64":
			x = &runtime.GoValue{V: complex64(complex(float64(iv), 0))}
		case "complex128":
			x = &runtime.GoValue{V: complex(float64(iv), 0)}
		default:
			x = maskInt(iv, n)
		}
	}
	// assigning into a float32 slot narrows the way T(x) does —
	// `var f float32 = 0.1` stores the float64 that reads back as
	// float32(0.1), not the source literal's extra bits.
	if fv, ok := runtime.Unwrap(x).(float64); ok {
		switch basicNameOf(utd) {
		case "float32":
			x = float64(float32(fv))
		case "complex64":
			x = &runtime.GoValue{V: complex64(complex(fv, 0))}
		case "complex128":
			x = &runtime.GoValue{V: complex(fv, 0)}
		}
	}
	switch utd.Kind {
	case runtime.KindStruct:
		// an anonymous struct literal assigned to a named struct type
		// takes the declared tag: `var s S = struct{x int}{...}` binds
		// S's method set, not the literal's anonymous typedef. The
		// struct keeps its own Def (fields live there); the Named wrap
		// carries the declared identity.
		if _, ok := x.(*runtime.Struct); ok && tagIsNamed(td) {
			x = runtime.Tag(td, x)
		}
	case runtime.KindMap, runtime.KindSlice, runtime.KindArray, runtime.KindChan:
		if ct := containerTyp(x); ct == nil {
			// a declared container type stamps the value so element
			// reads/writes coerce and missing-key reads yield the
			// declared element zero instead of NIL.
			x = stampContainerTyp(x, td)
		} else if !v.sameTypeDef(ct, td) {
			if v.sameTypedef(ct, td) || v.hostElemTwin(f, ct, td) {
				// a host-produced container tagged with the target
				// type's twin — a host []fs.DirEntry feeding a
				// source-interpreted io/fs's `[]DirEntry` slot, or a
				// host []ast.Stmt feeding go/ast's `[]N` with N=Stmt —
				// re-tags to the declared type: its elements are
				// already script values (GoValue boxes dispatching
				// by reflection).
				x = stampContainerTyp(x, td)
			} else {
				// two named container types do not re-bind (Go:
				// named-to-named needs a conversion); anonymous/
				// underlying shapes may re-bind only when the shapes
				// match element-for-element.
				if ct.Name != "" && td.Name != "" {
					f.trap("cannot use %s as %s", tdName(ct), tdName(td))
				}
				if !v.tdShapeEval(f, ct, td) {
					f.trap("cannot use %s as %s", tdName(ct), tdName(td))
				}
				// an assignable value takes the slot's declared type: `var n
				// nat = []Word{...}` reads back as nat (its method set), not
				// as the source value's anonymous []Word tag.
				x = stampContainerTyp(x, td)
			}
		}
	}
	switch td.Kind {
	case runtime.KindNamedBasic:
		// declared types and sized-int builtins tag the bound value —
		// without the tag, arithmetic on `var x uint8` loses its width
		// (maskInt at bind time wraps the constant, but -x has nothing
		// to re-wrap against). int64 and float32 tag too, so %T spells
		// the declared width; int and float64 stay bare since the bare
		// value already spells them.
		if declaredType(td) || sizedIntName(td.Name) ||
			td.Name == "int64" || td.Name == "float32" {
			return runtime.TagShared(td, x)
		}
	case runtime.KindPointer, runtime.KindFunc:
		// named pointer/func types tag the bound value so asserts
		// check declared identity and member access sees only the
		// declared method set — including bound named types like
		// bufio.SplitFunc that carry no Spec. Anonymous *T/func()
		// binds stay bare — they carry the pointee's members (T's
		// method set promotes).
		if tagIsNamed(td) {
			return runtime.Tag(td, x)
		}
	}
	return x
}

// convertHostFunc converts a boxed host function when its reflected
// signature matches the target's underlying signature. Bound func results
// (context.CancelFunc) ride GoValue boxes, unlike script function values.
func (v *VM) convertHostFunc(td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool) {
	gv, ok := x.(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	rt := hostbridge.TypeOf(gv.V)
	if rt == nil || rt.Kind() != hostbridge.KindFunc {
		return nil, false
	}
	matches := td.Name != "" && rt.String() == runtime.DisplayName(td)
	if !matches {
		if sig := v.reflectFuncTypedef(rt); sig != nil {
			ut := v.peelNamed(td)
			if ut == nil {
				ut = td
			}
			matches = v.sigTypEq(ut, sig)
		}
	}
	if !matches {
		return nil, false
	}
	return runtime.Tag(td, x), true
}

// convertShared shares the container a map/chan typedef conversion
// aliases: cur is the value's declared shape when one is known.
func (v *VM) convertShared(td *runtime.TypeDef, x runtime.Value, cur *runtime.TypeDef, ok bool) (runtime.Value, error) {
	if !ok {
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
	}
	if cur != nil && !v.convShapeEq(cur, td) {
		return nil, fmt.Errorf("cannot convert %s to %s", tdName(cur), tdName(td))
	}
	return runtime.TagShared(td, x), nil
}

// convertContainer implements map and chan typedef conversions: identical
// underlying shapes share the same backing (keys are part of a map's
// shape). The Named wrap keeps the declared tag while operations resolve
// through to the shared container — Go's conversion aliases both.
func (v *VM) convertContainer(td *runtime.TypeDef, x runtime.Value) (runtime.Value, error) {
	var cur *runtime.TypeDef
	ok := false
	switch td.Kind {
	case runtime.KindMap:
		if c, isMap := x.(*runtime.Map); isMap {
			cur, ok = c.Typ, true
		}
	case runtime.KindChan:
		if c, isChan := x.(*runtime.Chan); isChan {
			cur, ok = c.Typ, true
		}
	}
	return v.convertShared(td, x, cur, ok)
}

// convertStruct implements `S(x)` on struct typedefs: legal when the
// source is a struct whose field list matches the target's (the
// approximation of Go's identical-underlying rule — field types and tags
// are not modeled). The result is a copy carrying the target's typedef.
// srcTag is the declared tag convert peeled off x, when it had one.
func (v *VM) convertStruct(td *runtime.TypeDef, x runtime.Value, srcTag *runtime.TypeDef) (runtime.Value, error) {
	s, ok := x.(*runtime.Struct)
	if !ok {
		if dv, isRef := runtime.Deref(x); isRef {
			s, ok = dv.(*runtime.Struct)
		}
	}
	if !ok {
		// a host struct box converts to a declared type over the same
		// host struct — `type MyBuf bytes.Buffer; MyBuf(b)` — or to
		// the bound type itself; gc copies the struct, so the tagged
		// result wraps a snapshot, not the shared box. The source must
		// BE the value: `var b bytes.Buffer` reads with the struct's
		// declared tag, while a real host pointer (NewBufferString's
		// *bytes.Buffer) has no value tag — `MyBuf(p)` stays a convert
		// error like gc.
		if u := v.peelNamed(td); u != nil && u.HostNew != nil {
			if gv, isGV := v.hostStructBox(x, u, srcTag); isGV {
				want := hostbridge.TypeOf(u.HostNew())
				wantPtr := want != nil && want.Kind() == hostbridge.KindPtr
				if nv, ok := runtime.HostStructSnapshot(gv, wantPtr); ok {
					return &runtime.Named{Typ: td, V: nv}, nil
				}
			}
		}
		return nil, fmt.Errorf("cannot convert %s to %s", typeNameOf(x), tdName(td))
	}
	if s.Def != nil && s.Def != td && !runtime.StructFieldsEq(s.Def, td) {
		return nil, fmt.Errorf("cannot convert %s to %s", tdName(s.Def), tdName(td))
	}
	return &runtime.Struct{Def: td, Fields: append([]runtime.Value{}, s.Fields...)}, nil
}

// hostStructBox reports whether x boxes the host struct value u names,
// returning the box. A `var b bytes.Buffer` slot carries the struct's
// declared tag, so the tag convert peeled off (srcTag) must name u's
// chain. An untagged box is only the value when it holds T itself (a
// host call returning the struct); one holding *T is a real host
// pointer — `MyBuf(p)` must fail like gc.
func (v *VM) hostStructBox(x runtime.Value, u, srcTag *runtime.TypeDef) (*runtime.GoValue, bool) {
	gv, ok := runtime.Unwrap(x).(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	want := hostbridge.TypeOf(u.HostNew())
	if want == nil {
		return nil, false
	}
	// a bound type's HostNew spells its struct either as T (time.Time)
	// or *T (bytes.Buffer); the value a T box may hold is T either way.
	wantT := want
	if want.Kind() == hostbridge.KindPtr {
		wantT = want.Elem()
	}
	if wantT.Kind() != hostbridge.KindStruct {
		return nil, false
	}
	rt := hostbridge.TypeOf(gv.V)
	// a T-typed source's box holds T or *T — `var b T` storage and a
	// snapshot alike are the struct's storage either way.
	rtT := rt
	if rt != nil && rt.Kind() == hostbridge.KindPtr {
		rtT = rt.Elem()
	}
	if srcTag != nil {
		// the declared tag names the source's type: a `var b T` slot
		// tags T (peels to u); a *T tag peels to a pointer, not u.
		tag := v.peelNamed(srcTag)
		if tag == nil {
			tag = srcTag
		}
		// a `*p` read tags the source with the pointee's interned
		// typedef — it spells the same host struct by HostIdent, not
		// the bound type's declared name (`Tpl(*t)`).
		same := v.sameTypeDef(tag, u)
		if !same && tag.HostIdent != nil {
			same = tag.HostIdent == wantT
		}
		if !same || rtT != wantT {
			return nil, false
		}
		return gv, true
	}
	if rt == wantT {
		return gv, true
	}
	return nil, false
}

// hostPtrConv reports whether x is a host pointer box whose type is
// exactly the pointer type td spells: td's element is a bound host
// type, so `P(x)` is Go's identical-underlying-type conversion.
func (v *VM) hostPtrConv(td *runtime.TypeDef, x runtime.Value) bool {
	if !hostPtrBox(x) || v.H.ElemOf == nil {
		return false
	}
	et, err := v.H.ElemOf(v.peelNamed(td))
	if err != nil || et == nil {
		return false
	}
	if a := v.peelAlias(et); a != nil {
		et = a
	}
	// a declared pointee (`type MyBuf bytes.Buffer`) peels to the host
	// type it names before the identity check — `(*MyBuf)(p)` shares
	// p's box like gc shares the pointer.
	if u := v.peelNamed(et); u != nil {
		et = u
	}
	if et.HostNew == nil {
		return false
	}
	rt := hostbridge.TypeOf(et.HostNew())
	if rt == nil {
		return false
	}
	if rt.Kind() != hostbridge.KindPointer {
		rt = hostbridge.PointerTo(rt)
	}
	return rt == hostbridge.TypeOf(x.(*runtime.GoValue).V)
}

// convShapeEq reports whether two typedefs have identical underlying
// shape for a conversion: both peel through declared chains to their
// structural spelling — `type C B` gives B's shape, `Wrap[int]` gives
// []int — while element positions compare by written identity, so []MyInt
// does not spell []int.
func (v *VM) convShapeEq(a, b *runtime.TypeDef) bool {
	return runtime.NewShapeEq(sigResolver{v}).Conv(a, b)
}

// underlyingShape spells a typedef's underlying shape. Declared chain
// heads (type C B, aliases) peel away; composite shapes spell their type
// expression with generic binds substituted.
func (v *VM) underlyingShape(td *runtime.TypeDef) string {
	return runtime.NewShapeEq(sigResolver{v}).UnderlyingShape(td)
}

// elemFamily classifies a slice element typedef for the special string
// conversions: 'b' when its underlying is byte-family (byte, uint8, or a
// named type on them like `type MyByte byte`), 'r' for rune-family, else
// 0 — mirroring Go's `[]byte(s)` / `[]rune(s)` rule.
func (v *VM) elemFamily(et *runtime.TypeDef) byte {
	u := v.peelNamed(et)
	if u == nil {
		return 0
	}
	name := u.Name
	if name == "" {
		if id, ok := u.Anon.(*ast.Ident); ok {
			name = id.Name
		}
	}
	switch name {
	case "byte", "uint8":
		return 'b'
	case "rune", "int32":
		return 'r'
	}
	return 0
}

func toFloat(v runtime.Value) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case *runtime.Named:
		return toFloat(x.V)
	}
	return 0
}
func stringFromInt(sx int64) string {
	if sx < 0 || sx > utf8.MaxRune {
		return "�"
	}
	return string(rune(sx))
}
func convComplex(x runtime.Value) (complex128, bool) {
	switch n := x.(type) {
	case int64:
		return complex(float64(n), 0), true
	case float64:
		return complex(n, 0), true
	case *runtime.GoValue:
		if cv, _, ok := asComplex(n); ok {
			return cv, true
		}
	}
	return 0, false
}
