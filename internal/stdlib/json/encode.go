package stdjson

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"reflect"
	"sort"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// goJSON marshals a script value into the shape encoding/json expects:
// structs become field-name maps, runtime maps/slices recurse, GoValue
// unwraps. c carries the engine's type-resolution hooks — embedded
// fields promote through them.
func goJSON(c runtime.MemberShapeCaller, v any) any {
	return goJSONSeen(c, v, map[any]bool{}, false)
}

// jsonReadPathAddr is jsonReadPath plus a flag reporting whether the
// walk crossed pointer storage — a promoted field below a *E embed
// sits in real pointee storage, so it stays addressable even when the
// outer struct marshals by value (gc's CanAddr follows the pointer
// hop). The hop shows in the field value: a pointer embed stores a
// Cell/ref, a value embed stores the Struct itself.
func jsonReadPathAddr(s *runtime.Struct, path []int) (runtime.Value, bool, bool) {
	cur := s
	crossed := false
	for h := 0; h < len(path)-1; h++ {
		f := cur.Fields[path[h]]
		if jsonIsPtrValue(f) {
			crossed = true
		}
		st := runtime.StructOf(f)
		if st == nil {
			return nil, false, false
		}
		cur = st
	}
	return cur.Fields[path[len(path)-1]], true, crossed
}

// goJSONSeen is goJSON carrying a path set of live container
// pointers: re-encountering one means a reference cycle, which gc
// answers with UnsupportedValueError (a jsonCycle marker carries that
// error out through the host encoder's channel). addr reports whether
// v sits in addressable storage — a field of an addressable struct, a
// slice element, a cell/ref pointee — so pointer-receiver marshalers
// are in scope like gc's CanAddr fields.
func goJSONSeen(c runtime.MemberShapeCaller, v any, seen map[any]bool, addr bool) any {
	// a value whose method set offers MarshalJSON encodes itself —
	// gc's marshalerEncoder calls it instead of walking the value by
	// shape. A nil pointer/interface answers null below without a call
	// (gc's nil-pointer exception); a nil slice or map has no such exception.
	switch v.(type) {
	case nil, runtime.Nil: // the untyped nil of json.Marshal(nil)
		return nil
	default:
		if !jsonNilish(v) || jsonNilContainer(v) {
			pv := jsonMarshalProbe(v, addr)
			if m, ok := runtime.IfaceMember(c, pv, "MarshalJSON"); ok && !jsonOtherShape(m) {
				if r, err := runtime.CallMethod(c, m, nil); err == nil {
					if b, e, ok := jsonMarshalResult(r); ok {
						if e != nil {
							return &jsonScriptErr{sv: e, method: "MarshalJSON", operand: v}
						}
						// gc compacts the method's output, so a malformed
						// one fails under the operand's type.
						var raw json.RawMessage
						if err := json.Unmarshal(b, &raw); err != nil {
							return &jsonScriptErr{sv: stdlib.ErrVal(err), method: "MarshalJSON", operand: v}
						}
						return raw
					}
				}
			}
			// MarshalText fires only when MarshalJSON does not; its
			// bytes are UTF-8 text re-emitted as a JSON string, not a
			// raw literal like MarshalJSON's output.
			if m, ok := runtime.IfaceMember(c, pv, "MarshalText"); ok && !jsonOtherShape(m) {
				if r, err := runtime.CallMethod(c, m, nil); err == nil {
					if b, e, ok := jsonMarshalResult(r); ok {
						if e != nil {
							return &jsonScriptErr{sv: e, method: "MarshalText", operand: v}
						}
						return string(b)
					}
				}
			}
		}
	}
	if u, ok := jsonUnsupportedValue(c, v); ok {
		return u
	}
	switch x := v.(type) {
	case *runtime.Named:
		if x.Typ != nil && x.Typ.Name == "encoding/json.Number" {
			// the host encoder spells it as a number and validates it.
			if s, ok := runtime.Unwrap(x.V).(string); ok {
				return json.Number(s)
			}
		}
		// gc encodes a 32-bit float at its own precision — re-tag the
		// payload as float32 instead of widening to float64.
		if f, ok := x.V.(float64); ok && jsonUnderlyingName(x.Typ) == "float32" {
			return float32(f)
		}
		// unsigned basics store int64 internally; a decode that fit a
		// uint64 through ParseUint (>MaxInt64) reads back negative —
		// re-read the payload through the unsigned tag before emitting.
		if i, ok := x.V.(int64); ok && i < 0 {
			if un := jsonUnderlyingName(x.Typ); jsonIntName(un) {
				if _, signed := jsonIntWidth(un); !signed {
					return goJSONSeen(c, uint64(i), seen, addr && !jsonTypIsIface(x.Typ))
				}
			}
		}
		if x.Typ != nil && x.Typ.File != nil && x.Typ.Kind != runtime.KindPointer && !jsonTypIsIface(x.Typ) {
			// type T time.Time: encoded by its fields, not its methods
			if v, ok := withoutMethods(x.V); ok {
				return v
			}
		}
		if st, isStruct := x.V.(*runtime.Struct); isStruct && x.Typ != nil && st.Def != x.Typ && !jsonTypIsIface(x.Typ) {
			// T(v) of a struct keeps the type that v had
			if p, ok := withoutOwnMethods(st, st.Def); ok {
				return goJSONSeen(c, p, seen, addr)
			}
		}
		if p, ok := convertedPointee(c, x); ok {
			if jsonSeen(seen, x.V) {
				return jsonCycle{via: typeStrOf(x)}
			}
			defer delete(seen, x.V)
			return goJSONSeen(c, p, seen, true)
		}
		// the contents of an interface-typed tag are a copy —
		// gc never treats them as addressable
		return goJSONSeen(c, x.V, seen, addr && !jsonTypIsIface(x.Typ))
	case *runtime.Cell:
		if jsonSeen(seen, x) {
			return jsonCycle{via: typeStrOf(x)}
		}
		defer delete(seen, x)
		return goJSONSeen(c, x.Value(), seen, true)
	case *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		// a pointer to a field or element (`&s.F`, `&arr[i]`) encodes
		// its pointee like any other pointer — passing the ref through
		// would reflect on its bookkeeping fields. Guard it like a Cell:
		// `s.V = &s.V` revisits the same ref.
		if jsonSeen(seen, x) {
			return jsonCycle{via: typeStrOf(x)}
		}
		defer delete(seen, x)
		if el, ok := runtime.Deref(x); ok {
			return goJSONSeen(c, el, seen, true)
		}
		return nil
	case *runtime.TypedNil, *runtime.IfaceNil:
		// a nil pointer/interface field marshals as null — passing the
		// wrapper through would reflect on its bookkeeping fields.
		return nil
	case *runtime.Struct:
		if jsonSeen(seen, x) {
			// a struct only recurs through a pointer to it — gc names
			// that pointer type.
			return jsonCycle{via: "*" + typeStrOf(x)}
		}
		defer delete(seen, x)
		// structs marshal in DECLARATION order (encoding/json never
		// sorts struct fields) — an ordered map keeps that visible.
		// Anonymous embeds flatten: promoted fields emit in place, a
		// name tag on the embed demotes it to a named member, and a
		// depth/tag tie for one key drops every candidate (gc emits
		// nothing — not even a null — for an ambiguous key).
		var o orderedObject
		ents := jsonMarshalLive(jsonStructFields(c, x.Def))
		for _, e := range ents {
			f, ok, crossed := jsonReadPathAddr(x, e.path)
			if !ok {
				// a nil pointer embed's promoted fields are
				// unreachable — gc omits them entirely
				continue
			}
			if e.omit || e.omitZero {
				ft := jsonPathTyp(c, x.Def, e.path)
				if e.omit && jsonIsEmpty(c, f, ft) || e.omitZero && jsonOmitZero(c, f, ft) {
					continue
				}
			}
			// a field is addressable when the struct is, and also
			// when its promoted path crosses a pointer embed (the
			// pointee is real storage either way); an
			// interface-declared leaf holds a copy, never addressable.
			iface := jsonPathIsIface(c, x.Def, e.path)
			faddr := (addr || crossed) && !iface
			fv := goJSONSeen(c, f, seen, faddr)
			// `,string` applies to the DECLARED kind: interface
			// fields marshal normally even when the tag asks.
			if e.asStr && !iface {
				// a MarshalText result is already the member's content
				// — quoting it like a raw string would double-wrap it.
				_, isStr := fv.(string)
				_, hasText := runtime.IfaceMember(c, jsonMarshalProbe(f, faddr), "MarshalText")
				if !(isStr && hasText) {
					if lit, ok := jsonStringLit(f); ok {
						fv = lit
					}
				}
			}
			o.add(e.key, fv)
		}
		return o
	case *runtime.Slice:
		if jsonSeen(seen, x) {
			return jsonCycle{via: typeStrOf(x)}
		}
		defer delete(seen, x)
		// a []byte marshals as a base64 string — named element types
		// count too ([]MyByte), while an [N]byte array stays
		// element-wise. An element type implementing a marshaler
		// demotes the slice to the element-wise path like gc.
		if x.Typ != nil && !stdlib.IsArrayTyp(x.Typ) && jsonSliceIsByte(c, x.Typ) {
			if bs, ok := x.Bytes(); ok {
				return bs
			}
		}
		if x.Typ != nil && !stdlib.IsArrayTyp(x.Typ) && jsonSliceIsByte(c, x.Typ) && !jsonElemMarshals(c, x.Elems()) {
			out := make([]byte, len(x.Elems()))
			for i, e := range x.Elems() {
				u, _ := runtime.Unwrap(e).(int64)
				out[i] = byte(u)
			}
			return out
		}
		out := make([]any, len(x.Elems()))
		// slice elements marshal through their backing array, which
		// gc always treats as addressable; array elements keep the
		// array's own addressability, and interface-held elements
		// are copies (never addressable).
		eaddr := true
		if x.Typ != nil && stdlib.IsArrayTyp(x.Typ) {
			eaddr = addr
		}
		if jsonIfaceElem(c, x.Typ) {
			eaddr = false
		}
		for i, e := range x.Elems() {
			out[i] = goJSONSeen(c, e, seen, eaddr)
		}
		return out
	case *runtime.Map:
		if jsonSeen(seen, x) {
			return jsonCycle{via: typeStrOf(x)}
		}
		defer delete(seen, x)
		m := make(map[string]any, x.Len())
		var all orderedObject // every member, once two share a name
		kt := jsonMapKeyTyp(c, x.Typ)
		for i := 0; i < x.Len(); i++ {
			k, e := x.At(i)
			kk := jsonMapKeyName(c, k, kt, 0)
			name, ok := kk.(string)
			if !ok {
				return kk
			}
			// a map value is a copy — never addressable
			ev := goJSONSeen(c, e, seen, false)
			if _, dup := m[name]; dup && all.keys == nil {
				// two keys share a name (their MarshalText agrees, or one
				// is a string): gc writes both members.
				for n, v := range m {
					all.add(n, v)
				}
			}
			if all.keys != nil {
				all.add(name, ev)
			}
			m[name] = ev
		}
		if all.keys != nil {
			sort.Stable(byKey(all))
			return all
		}
		return m
	case *runtime.GoValue:
		return x.V
	case map[any]any: // hostbridge.GoNative's *runtime.Map output — keys stringify
		if len(x) > 0 {
			if jsonSeen(seen, reflect.ValueOf(x).UnsafePointer()) {
				return jsonCycle{via: fmt.Sprintf("%T", x)}
			}
			defer delete(seen, reflect.ValueOf(x).UnsafePointer())
		}
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[stdlib.Str(k)] = goJSONSeen(c, e, seen, false)
		}
		return m
	case map[string]any: // jsonHostArg's restored container copy
		if len(x) > 0 {
			if jsonSeen(seen, reflect.ValueOf(x).UnsafePointer()) {
				return jsonCycle{via: fmt.Sprintf("%T", x)}
			}
			defer delete(seen, reflect.ValueOf(x).UnsafePointer())
		}
		for k, e := range x {
			x[k] = goJSONSeen(c, e, seen, false)
		}
		return x
	case []any: // hostbridge.GoNative's *runtime.Slice output
		if len(x) > 0 {
			if jsonSeen(seen, reflect.ValueOf(x).UnsafePointer()) {
				return jsonCycle{via: fmt.Sprintf("%T", x)}
			}
			defer delete(seen, reflect.ValueOf(x).UnsafePointer())
		}
		for i, e := range x {
			x[i] = goJSONSeen(c, e, seen, false)
		}
		return x
	default:
		return v
	}
}

// withoutOwnMethods returns the fields of st as a value of the struct type
// that def is declared as: it has the methods its embedded fields promote and
// none of def's own. ok is false when def does not fit st.
func withoutOwnMethods(st *runtime.Struct, def *runtime.TypeDef) (p *runtime.Struct, ok bool) {
	if def == nil || st.Def == nil || !runtime.StructFieldsEq(st.Def, def) {
		return nil, false
	}
	return &runtime.Struct{Def: runtime.StructShape(def), Fields: st.Fields}, true
}

// convertedPointee returns what the pointer x points to as a value of the type
// its tag names: (*T)(p) shares the variable of p, whose own type can have
// methods and struct tags that T does not. ok is false when x is no pointer or
// the variable has that type already.
func convertedPointee(c runtime.MemberShapeCaller, x *runtime.Named) (v runtime.Value, ok bool) {
	if !jsonIsPtrValue(x.V) || c == nil || x.Typ == nil {
		return nil, false
	}
	pt := x.Typ
	for i := 0; pt.Kind != runtime.KindPointer; i++ {
		next := jsonNextTyp(c, pt)
		if next == nil || next == pt || i == 16 {
			return nil, false
		}
		pt = next
	}
	et, err := c.ElemOf(pt)
	if err != nil || et == nil || et.Kind == runtime.KindPointer || et.HostNew != nil || jsonTypIsIface(et) {
		return nil, false
	}
	el, ok := runtime.Deref(x.V)
	if !ok {
		return nil, false
	}
	if n, isNamed := el.(*runtime.Named); isNamed {
		if n.Typ == et {
			return nil, false
		}
		el = n.V
	}
	switch el := el.(type) {
	case *runtime.Struct:
		if el.Def == et {
			return nil, false
		}
		return withoutOwnMethods(el, jsonEmbedShape(c, et))
	case *runtime.Slice:
		c := *el
		c.Typ = et
		return &c, el.Typ != et
	case *runtime.Map:
		c := el.Header()
		c.Typ = et
		return c, el.Typ != et
	case int64, float64, string, bool:
		return runtime.Tag(et, el), true
	}
	return nil, false
}

func (o *orderedObject) add(key string, val any) {
	o.keys = append(o.keys, key)
	o.vals = append(o.vals, val)
}

// byKey sorts an orderedObject's members by name.
type byKey orderedObject

func (o byKey) Len() int           { return len(o.keys) }
func (o byKey) Less(i, j int) bool { return o.keys[i] < o.keys[j] }
func (o byKey) Swap(i, j int) {
	o.keys[i], o.keys[j] = o.keys[j], o.keys[i]
	o.vals[i], o.vals[j] = o.vals[j], o.vals[i]
}

// jsonSliceIsByte reports whether td's element type is byte/uint8 —
// a named byte typedef counts too, matching gc's `[]MyByte` base64
// rule. The AST `byte`/`uint8` spelling alone is not enough: a
// scope may shadow `byte` (`type byte string`), so the element
// resolves to its typedef and the UNDERLYING name decides.
func jsonSliceIsByte(c runtime.MemberShapeCaller, td *runtime.TypeDef) bool {
	et := td.Elem
	if et == nil && c != nil {
		// a named element type resolves through the caller —
		// `[]MyByte` spells its elem "main.MyByte", not "uint8".
		if r, err := c.ElemOf(td); err == nil {
			et = r
		}
	}
	if et == nil {
		return false
	}
	un := jsonUnderlyingName(et)
	return un == "byte" || un == "uint8"
}

// jsonElemMarshals reports whether the slice's element type carries
// MarshalJSON/MarshalText — gc skips the []byte base64 shortcut
// then. Every element shares one static type, so one probe decides;
// slice elements are addressable, so pointer receivers count too.
func jsonElemMarshals(c runtime.MemberShapeCaller, elems []runtime.Value) bool {
	if len(elems) == 0 {
		return false
	}
	pv := jsonMarshalProbe(elems[0], true)
	if m, ok := runtime.IfaceMember(c, pv, "MarshalJSON"); ok && jsonMarshalerMember(m) {
		return true
	}
	m, ok := runtime.IfaceMember(c, pv, "MarshalText")
	return ok && jsonMarshalerMember(m)
}

// jsonOtherShape reports whether m is known to have another signature than
// `func() ([]byte, error)`, so that its type is no marshaler.
func jsonOtherShape(m runtime.Value) bool {
	switch fn := m.(type) {
	case *runtime.BoundMethod:
		return fn.Fn != nil && fn.Fn.Decl != nil && !jsonMarshalerMember(m)
	case *runtime.BuiltinFunc:
		return (fn.Method != nil || fn.NilEmbed != nil) && !jsonMarshalerMember(m)
	}
	return false
}

// jsonMarshalerMember reports whether the member m is a method
// callable as `func() ([]byte, error)` — gc's signature for both
// json.Marshaler and encoding.TextMarshaler. A same-named method
// with another signature does not satisfy the interface, so the
// base64 shortcut stays on (a `MarshalJSON() string` changes
// nothing under gc).
func jsonMarshalerMember(m runtime.Value) bool {
	switch fn := m.(type) {
	case *runtime.BoundMethod:
		if fn.Fn == nil || fn.Fn.Decl == nil {
			return false
		}
		return jsonMarshalerFuncType(fn.Fn, fn.Fn.Decl.Type)
	case *runtime.BuiltinFunc:
		if fn.NilEmbed != nil {
			return fn.NilEmbed.Decl == nil || jsonMarshalerFuncType(fn.NilEmbed, fn.NilEmbed.Decl.Type)
		}
		// the reflected method's signature carries its receiver as
		// In(0); the bound call must return ([]byte, error).
		if fn.Method == nil {
			return false
		}
		mt := fn.Method.Type
		return mt.NumIn() == 1 && mt.NumOut() == 2 &&
			mt.Out(0) == reflect.TypeOf([]byte(nil)) &&
			mt.Out(1) == reflect.TypeOf((*error)(nil)).Elem()
	}
	return false
}

// jsonMarshalerFuncType reports whether the declared method type of
// fn spells `func() ([]byte, error)`: no parameters (the
// BoundMethod's decl carries no receiver) and exactly two results
// resolving — through package-scope `type X = Y` aliases — to
// `[]byte` and `error`.
func jsonMarshalerFuncType(fn *runtime.Function, ft *ast.FuncType) bool {
	if ft == nil {
		return false
	}
	if ft.Params != nil && len(ft.Params.List) > 0 {
		return false
	}
	if ft.Results == nil || len(ft.Results.List) != 2 {
		return false
	}
	// each result must be a single name or unnamed — `([]byte, b)`
	// shapes cannot spell the marshaler signature.
	for _, r := range ft.Results.List {
		if len(r.Names) > 1 {
			return false
		}
	}
	return jsonBytesExpr(ft.Results.List[0].Type, fn) && jsonErrorExpr(ft.Results.List[1].Type, fn)
}

// jsonBytesExpr reports whether e in the signature of fn is []byte.
func jsonBytesExpr(e ast.Expr, fn *runtime.Function) bool {
	at, ok := jsonResolveAlias(e, fn, nil).(*ast.ArrayType)
	return ok && at.Len == nil && jsonByteExpr(at.Elt, fn)
}

// jsonErrorExpr reports whether e in the signature of fn is error.
func jsonErrorExpr(e ast.Expr, fn *runtime.Function) bool {
	id, ok := jsonResolveAlias(e, fn, nil).(*ast.Ident)
	return ok && id.Name == "error" && jsonPkgTypeSpec(fn, "error") == nil
}

// jsonResolveAlias follows package-scope `type X = Y` aliases out
// of an ident, returning the final type expression. A defined
// (non-alias) type stops the walk — `type B []byte` is never
// identical to []byte under gc's signature identity. `seen` guards
// alias cycles the parser would still have accepted.
func jsonResolveAlias(e ast.Expr, fn *runtime.Function, seen map[string]bool) ast.Expr {
	id, ok := e.(*ast.Ident)
	if !ok || seen[id.Name] {
		return e
	}
	spec := jsonPkgTypeSpec(fn, id.Name)
	if spec == nil || !spec.Assign.IsValid() {
		return e
	}
	if seen == nil {
		seen = map[string]bool{}
	}
	seen[id.Name] = true
	return jsonResolveAlias(spec.Type, fn, seen)
}

// jsonPkgTypeSpec finds the TypeSpec declaring name in fn's package
// files, or nil when the name is not declared at package scope.
func jsonPkgTypeSpec(fn *runtime.Function, name string) *ast.TypeSpec {
	return runtime.PackageTypeSpec(fn, name)
}

// jsonByteExpr reports whether e resolves to the predeclared byte or
// uint8 element of a `[]byte` result — a package-scope defined
// `type byte …` shadow turns the spelling off.
func jsonByteExpr(e ast.Expr, fn *runtime.Function) bool {
	e = jsonResolveAlias(e, fn, nil)
	id, ok := e.(*ast.Ident)
	if !ok || (id.Name != "byte" && id.Name != "uint8") {
		return false
	}
	return jsonPkgTypeSpec(fn, id.Name) == nil
}

// jsonNilContainer reports whether v is the nil value of a slice, map, func
// or channel type, whose methods a marshal calls like those of any value.
func jsonNilContainer(v any) bool {
	if n, ok := v.(*runtime.Named); ok {
		v = n.V
	}
	td := runtime.NilDeclaredTyp(v)
	return td != nil && td.Kind != runtime.KindPointer && !jsonTypIsIface(td)
}

// jsonMarshalProbe spells the value the marshaler probes run on: an
// addressable operand (gc's CanAddr) sees pointer-receiver
// MarshalJSON/MarshalText too, which a Cell wrapper surfaces through
// IfaceMember. A value that already carries a reference shape needs
// no wrapper.
func jsonMarshalProbe(v any, addr bool) any {
	if !addr {
		return v
	}
	switch v.(type) {
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return v
	}
	return &runtime.Cell{Elem: v}
}

// jsonTypIsIface reports whether td is declared as an interface type —
// the Kind flag for resolved typdefs, the AST for name-only ones
// (`interface{}` literal or an `any` spelling).
func jsonTypIsIface(td *runtime.TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Kind == runtime.KindInterface {
		return true
	}
	// ident-spelled interface underlyings (`type T any`, `type E error`)
	// resolve through IfaceBase — reading the spelling instead would
	// misjudge a shadowed `any` (`type any = int`) as an interface.
	if td.IfaceBase {
		return true
	}
	_, ok := runtime.TypeExpr(td).(*ast.InterfaceType)
	return ok
}

// jsonIfaceElem reports whether a slice/array typedef's element is
// interface-declared: its stored values are copies, never addressable.
func jsonIfaceElem(c runtime.ElemTyper, td *runtime.TypeDef) bool {
	if td == nil || c == nil {
		return false
	}
	et, err := c.ElemOf(td)
	return err == nil && jsonTypIsIface(et)
}

// jsonIsPtrValue reports whether v is pointer-ish storage — a Cell,
// field/index/deref ref, possibly inside a named tag.
func jsonIsPtrValue(v runtime.Value) bool {
	for {
		switch x := v.(type) {
		case *runtime.Named:
			v = x.V
		case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
			return true
		default:
			return false
		}
	}
}

// withoutMethods returns the struct that v, a value of a host type, holds
// as one of a type with the same exported fields and no methods.
func withoutMethods(v runtime.Value) (any, bool) {
	gv, ok := v.(*runtime.GoValue)
	if !ok {
		return nil, false
	}
	rv := reflect.ValueOf(gv.V)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct || rv.NumMethod() == 0 && reflect.PointerTo(rv.Type()).NumMethod() == 0 {
		return nil, false
	}
	var fields []reflect.StructField
	var values []reflect.Value
	for f, x := range rv.Fields() {
		if f.IsExported() {
			fields = append(fields, reflect.StructField{Name: f.Name, Type: f.Type, Tag: f.Tag, Anonymous: f.Anonymous})
			values = append(values, x)
		}
	}
	out := reflect.New(reflect.StructOf(fields)).Elem()
	for i, x := range values {
		out.Field(i).Set(x)
	}
	return out.Interface(), true
}

// jsonUnsupported stands in for a script value of a type JSON cannot
// spell (an iter.Seq from maps.Keys, a closure, a channel) in the host
// tree json.Marshal walks: its MarshalJSON fails with go's
// *json.UnsupportedTypeError, which jsonUnwrapErr digs back out — walking
// the builtin or closure struct instead would leak interpreter internals.
type jsonUnsupported struct{ e *json.UnsupportedTypeError }

// jsonUnsupportedValue reports the stand-in for a func or channel value,
// a nil one included: gc rejects those by static type.
func jsonUnsupportedValue(c runtime.ExprResolver, v any) (jsonUnsupported, bool) {
	n, _ := v.(*runtime.Named)
	inner := v
	if n != nil {
		inner = n.V
	}
	kind := reflect.Func
	switch x := inner.(type) {
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
	case *runtime.Chan:
		kind = reflect.Chan
	case *runtime.TypedNil, *runtime.IfaceNil:
		td := runtime.NilDeclaredTyp(x)
		if kind = jsonFuncOrChanKind(c, td); kind == reflect.Invalid {
			return jsonUnsupported{}, false
		}
	default:
		return jsonUnsupported{}, false
	}
	// the host type when the binary has one (iter.Seq[string]), else a
	// stand-in carrying the script spelling.
	var rt reflect.Type
	if n != nil {
		rt = runtime.HostIterSeqType(n.Typ)
	}
	if rt == nil {
		td := runtime.NilDeclaredTyp(inner)
		if tt, ok := c.(runtime.ValTyper); ok && td == nil {
			td = tt.TypeOf(v)
		}
		st := scriptTypeOf(c, td, typeStrOf(v))
		if st.kind == reflect.Invalid {
			st.kind = kind
		}
		rt = st
	}
	return jsonUnsupported{&json.UnsupportedTypeError{Type: rt}}, true
}

// jsonFuncOrChanKind is Func or Chan when that is td's underlying type,
// else Invalid.
func jsonFuncOrChanKind(c runtime.ExprResolver, td *runtime.TypeDef) reflect.Kind {
	for i := 0; td != nil && i < 16; i++ {
		switch runtime.TypeExpr(td).(type) {
		case *ast.FuncType:
			return reflect.Func
		case *ast.ChanType:
			return reflect.Chan
		}
		td = jsonNextTyp(c, td)
	}
	return reflect.Invalid
}

// jsonBadMapKey stands in for a map whose key type JSON cannot spell: a
// host map with such a key makes the encoder raise go's own
// *json.UnsupportedValueError.
type jsonBadMapKey = map[bool]any

// jsonUnwrapErr strips the *json.MarshalerError layers the host encoder
// adds around the package's own stand-ins (an ordered struct object, an
// unsupported or cyclic value), so callers see gc's exact error.
func jsonUnwrapErr(err error) error {
	for {
		me, ok := err.(*json.MarshalerError)
		if !ok {
			return err
		}
		// the encoder calls through an address, so Type is a pointer.
		switch me.Type {
		case reflect.TypeFor[*orderedObject](), reflect.TypeFor[*jsonUnsupported](), reflect.TypeFor[*jsonCycle]():
			err = me.Err
		default:
			return err
		}
	}
}

// jsonScriptErr ferries a script marshaler's error return through
// encoding/json's own error channel: the runtime value is not an
// error, so the wrapper presents it as one and the Marshal intrinsic
// unwraps it back out. operand is the value whose method failed —
// gc's MarshalerError names that nested type, not the marshal's
// top-level argument.
type jsonScriptErr struct {
	sv      runtime.Value
	method  string // "MarshalJSON" or "MarshalText"
	operand runtime.Value
}

func (u jsonUnsupported) MarshalJSON() ([]byte, error) { return nil, u.e }

func (e *jsonScriptErr) Error() string { return "json: script marshaler error" }

func (e *jsonScriptErr) MarshalJSON() ([]byte, error) {
	return nil, e
}
