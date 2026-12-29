package minireflect

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"reflect"
	"sort"
	"strings"
	"unicode"
	"unsafe"

	"github.com/podhmo/minigo/internal/templatefiles"

	"github.com/podhmo/minigo/internal/runtime"
)

// RValue is minigo's reflect.Value. A script-domain RValue views a script
// value and, when settable, its location; a host-domain RValue wraps a
// real reflect.Value of a host object.
type RValue struct {
	e  *Env
	vc runtime.VMCaller // the VM that produced this value, for Call/Member

	rv  reflect.Value    // host domain; valid iff the value is host-side
	val runtime.Value    // script-domain read view
	ref runtime.Value    // settable location (ref-view), or nil
	td  *runtime.TypeDef // static type of val
	ro  bool             // obtained through an unexported field
	// embedRO marks ro as coming only from an unexported EMBEDDED field
	// (Go's flagEmbedRO): selecting an exported field below it clears
	// the restriction, as reflect does for `type T struct{ inner }`.
	embedRO bool
	// keyID holds the root box a copy's map-key identity links back
	// to — set by LinkCopiedKey during an assignment copy.
	keyID any
	// mexpr marks the Func value of a host type's Method(i)/MethodByName:
	// the method expression's name. Call dispatches the receiver (in[0])
	// by that name on the concrete value, so a facade's own method —
	// EngineStdout.Write's output redirect — survives the reflect path
	// instead of being unwrapped to the API type's real method.
	mexpr string
	// symbol is the name of the wrapper the compiler generates for a
	// method that Method(i)/MethodByName found on another type than the
	// one declaring it, and method is that method.
	symbol string
	method *runtime.Function
	// rtSig overrides the host func's reported Type: a host method
	// enumerated on a pointer type spells its receiver *T publicly
	// (gc's Method.Type and Method.Func.Type agree), even though the
	// underlying real method takes the value form.
	rtSig reflect.Type
	// slot marks a script value of a bound host slice type (net.IP): host
	// loads it into rv, and wrote stores rv back.
	slot bool
}

// host reports whether this value delegates to a real reflect.Value.
func (v *RValue) host() bool {
	if v != nil && v.td != nil && v.td.HostNew != nil && (v.slot || !v.rv.IsValid()) {
		if rt := hostSliceType(v.td); rt != nil {
			v.load(rt)
		}
	}
	return v != nil && v.rv.IsValid()
}

// hostSliceType returns the host type that td binds when it is a slice,
// else nil.
func hostSliceType(td *runtime.TypeDef) reflect.Type {
	if td == nil || td.HostNew == nil {
		return nil
	}
	if rt := reflect.TypeOf(td.HostNew()); rt != nil && rt.Kind() == reflect.Slice {
		return rt
	}
	return nil
}

// load sets rv to the script value v views, of the host slice type rt. It
// is settable when v is.
func (v *RValue) load(rt reflect.Type) {
	x := v.get()
	cur := reflect.Zero(rt)
	switch p := runtime.Unwrap(x).(type) {
	case nil, runtime.Nil, *runtime.TypedNil:
	case *runtime.GoValue:
		if hv := reflect.ValueOf(p.V); hv.IsValid() && hv.CanConvert(rt) {
			cur = hv.Convert(rt)
		}
	default:
		hv, err := toHost(x, rt, v.e)
		if err != nil {
			trap("cannot view the value as a %s: %s", rt.String(), err)
		}
		cur = hv
	}
	if v.ref != nil {
		addressable := reflect.New(rt).Elem()
		addressable.Set(cur)
		cur = addressable
	}
	v.rv, v.slot = cur, true
}

// wrote stores rv back after a method changed it.
func (v *RValue) wrote() {
	if v.slot {
		v.set(runtime.Tag(v.td, &runtime.GoValue{V: v.rv.Interface()}))
	}
}

// LinkCopiedKey implements runtime.CopyKeyLinker: an assignment copy
// keys like its root box — gc's copied Value keeps the same data
// pointer, so copies of one Value compare equal while two distinct
// reflect.ValueOf calls on the same operand key differently.
func (v *RValue) LinkCopiedKey(orig any) {
	if o, ok := orig.(*RValue); ok && o.keyID != nil {
		v.keyID = o.keyID
		return
	}
	v.keyID = orig
}

// rkey tags a viewed location with the view's domain — gc's map key
// for a reflect.Value includes typ alongside the data pointer, so a
// pointer Value and its Elem() (same location, different kind of
// view) do not collide. The typedef itself is not the key: repeated
// Elem() walks mint a fresh descriptor per call, so keying on it
// would split equal views.
type rkey struct {
	via int // 0 = value view, 1 = settable ref view
	id  any
}

func (v *RValue) ContentKey() any {
	if v.host() {
		return v.rv
	}
	if !v.IsValid() {
		return rkey{0, nil} // the zero Value equals itself
	}
	// a script-domain view keys like the Value it models: a settable
	// view by the location it reads through (gc's data ptr), and any
	// other view by the root box copies link back to.
	if v.ref != nil {
		return rkey{1, runtime.RefKey(v.ref)}
	}
	// a reference-like viewed value IS gc's data word — reflect.ValueOf
	// on the same pointer/map/chan keys identically across calls,
	// while scalar and slice operands box fresh each call and key on
	// the copy-linked root box.
	switch x := runtime.Unwrap(v.val).(type) {
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return rkey{0, runtime.RefKey(x)}
	case *runtime.Map, *runtime.Chan:
		return rkey{0, x}
	}
	if v.keyID != nil {
		return v.keyID
	}
	return v
}

// get reads the current script value, through the ref when settable.
func (v *RValue) get() runtime.Value {
	if v.ref != nil {
		if d, ok := runtime.Deref(v.ref); ok {
			return d
		}
	}
	return v.val
}

// APIType spells the facade as reflect.Value — the public type the
// facade stands in for, so a host slot typed reflect.Value (a method
// expression's receiver) accepts it.
func (v *RValue) APIType() reflect.Type { return reflect.TypeOf(reflect.Value{}) }

// ifaceVal produces the interface{} payload: raw script values pass
// through untouched, host values stay boxed one level shallower.
// Boxing a script value into an interface copies it like a Go
// assignment — structs detach, slices/maps/pointers share — so a
// payload handed to Interface/Append/SetMapIndex/Send cannot alias
// the location it was read from.
func (v *RValue) ifaceVal() any {
	if v.host() && !v.slot {
		x := v.rv.Interface()
		// ValueOf(a reflect.Value) holds a host reflect.Value over the
		// facade; its payload is the facade value itself, so a callee
		// taking reflect.Value (text/template's builtins) sees the
		// original view, not a pointer to the facade struct.
		if hv, ok := x.(reflect.Value); ok {
			if hv.IsValid() && hv.CanInterface() {
				if rv, ok := hv.Interface().(*RValue); ok {
					return rv
				}
			}
			return v.e.wrapHost(v.vc, hv)
		}
		return x
	}
	x := v.get()
	var tag *runtime.TypeDef
	if n, ok := x.(*runtime.Named); ok {
		tag, x = n.Typ, n.V
	}
	if u, ok := x.(*runtime.UConst); ok {
		// a still-untyped constant boxes at its default type —
		// `args[i].Interface().(int)` must see an int, not the box;
		// the declared tag survives like a Named payload would.
		x, err := runtime.UConstNative(u)
		if err != nil {
			trap("%s", err)
		}
		if tag != nil {
			return runtime.Tag(tag, x)
		}
		return x
	}
	if tn, ok := x.(*runtime.TypedNil); ok {
		// .Interface() answers an `any`: a typed nil inside keeps its
		// dynamic type, so the interface value is NOT nil — `x == nil`
		// reports false like gc — which IfaceNil records; a bare
		// TypedNil compares equal to nil like a real nil pointer.
		td := tn.Typ
		if tag != nil {
			td = tag
		}
		return &runtime.IfaceNil{Typ: td}
	}
	if tag == nil && v.ref == nil && v.td != nil && v.td.Kind == runtime.KindPointer && otherType(v.td.Elem, deref(x)) ||
		tag == nil && otherType(v.td, x) {
		return runtime.Copy(runtime.TagShared(v.td, x))
	}
	return runtime.Copy(v.get())
}

// otherType reports whether x is a struct, slice or map that keeps another
// declared type than td, as the variable behind a converted pointer (*T)(p)
// does: the views that Elem and Addr make of it have the type td.
func otherType(td *runtime.TypeDef, x runtime.Value) bool {
	var own *runtime.TypeDef
	switch x := x.(type) {
	case *runtime.Struct:
		own = x.Def
	case *runtime.Slice:
		own = x.Typ
	case *runtime.Map:
		own = x.Typ
	}
	return own != nil && own.Spec != nil && td != nil && td.Spec != nil && own.Spec != td.Spec &&
		td.Kind != runtime.KindInterface && !td.IfaceBase && td.Kind != runtime.KindAlias && td.HostNew == nil
}

// deref returns what the pointer x points to, or nil.
func deref(x runtime.Value) runtime.Value {
	v, _ := runtime.Deref(x)
	return v
}

// mustValid traps on a zero/invalid Value like reflect does —
// `reflect: call of reflect.Value.X on zero Value`.
func (v *RValue) mustValid(op string) {
	if !v.IsValid() {
		trap("call of reflect.Value.%s on zero Value", op)
	}
}

// kindStr renders a kind for messages. Go's ValueError spells the
// invalid kind "zero", not its Kind().String() — every `call of
// reflect.Value.X on zero Value` trap goes through here.
func (v *RValue) kindStr() string {
	if k := v.Kind(); k != reflect.Invalid {
		return k.String()
	}
	return "zero"
}

// wrap builds a script-domain rvalue view. A nil caller defaults to
// the engine's recorded caller — secondary constructions (Type.Method
// Func, host method thunks) reach the VM through it all the same.
func (e *Env) wrap(vc runtime.VMCaller, val, ref runtime.Value, td *runtime.TypeDef) *RValue {
	if vc == nil {
		vc = e.caller()
	}
	// A GoValue boxing an *RValue is the script-side repr of a
	// reflect.Value this facade already views (e.g. a script func
	// returning reflect.Value). Adopt the inner view instead of
	// wrapping the box a second time — otherwise Kind() reads the
	// facade's struct shape while get() still yields the GoValue, and
	// Field/FieldByIndexErr trap "call of reflect.Value.Field on
	// struct Value" on a value that is a struct.
	if ref == nil {
		if gv, ok := val.(*runtime.GoValue); ok {
			if inner, ok := gv.V.(*RValue); ok && inner != nil {
				if inner.e == nil {
					inner.e = e
				}
				if inner.vc == nil {
					inner.vc = vc
				}
				return inner
			}
		}
	}
	return &RValue{e: e, vc: vc, val: val, ref: ref, td: td}
}

// Payload returns what fmt should print for v, mirroring fmt's
// one-level unwrap of a reflect.Value: the viewed [runtime.Value] in the
// script domain; in the host domain, the held value, or for one that
// cannot be interfaced its scalar value, or else v itself. The result may
// itself be an *RValue; it is not unwrapped again. Payload does not check
// [RValue.IsValid].
func (v *RValue) Payload() any {
	if v.host() {
		if v.rv.CanInterface() {
			return v.rv.Interface()
		}
		switch v.rv.Kind() {
		case reflect.Bool:
			return v.rv.Bool()
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return v.rv.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			return v.rv.Uint()
		case reflect.Float32, reflect.Float64:
			return v.rv.Float()
		case reflect.Complex64, reflect.Complex128:
			return v.rv.Complex()
		case reflect.String:
			return v.rv.String()
		}
		return v
	}
	return v.get()
}

// unwrap views a Named value through its underlying value so
// kind-dispatched accessors reach the concrete branch. The ref is
// dropped on purpose: get() prefers it, and dereferencing the same
// location hands the Named tag right back — forwarding it here was an
// infinite recursion (Index/Len/Cap on `ValueOf(&named).Elem()` never
// terminated). Callers keep v.td so kind strings still name the
// declared type; elements of named arrays lose ref addressability as
// a corner case.
func (v *RValue) unwrap() *RValue {
	x, ok := v.get().(*runtime.Named)
	if !ok {
		return v
	}
	w := v.e.wrap(v.vc, x.V, nil, v.td)
	w.ro = v.ro
	return w
}

// wrapHost builds a host-domain rvalue. A nil caller defaults to the
// engine's recorded caller, like wrap.
func (e *Env) wrapHost(vc runtime.VMCaller, rv reflect.Value) *RValue {
	if vc == nil {
		vc = e.caller()
	}
	return &RValue{e: e, vc: vc, rv: rv}
}

// wrapHostValues wraps one host result list, keeping the caller attached
// to every value like wrapHost does for a single result.
func (e *Env) wrapHostValues(vc runtime.VMCaller, rvs []reflect.Value) []*RValue {
	var out []*RValue
	for _, rv := range rvs {
		out = append(out, e.wrapHost(vc, rv))
	}
	return out
}

// typeOfValue derives a typedef from a dynamic script value, mirroring
// vm.typeOfValue closely enough for the facade.
func typeOfValue(e *Env, v runtime.Value) *runtime.TypeDef {
	switch x := v.(type) {
	case nil, runtime.Nil:
		return nil
	case *runtime.Named:
		if x.Typ != nil {
			return x.Typ
		}
		return typeOfValue(e, x.V)
	case *runtime.TypedNil:
		return x.Typ
	case *runtime.IfaceNil:
		// the tag IS the type: an interface-kind Typ is the nil
		// interface, a concrete Typ (*T) is an interface holding a
		// typed nil — reporting Typ keeps Kind() readable.
		return x.Typ
	case *runtime.Struct:
		return x.Def
	case *runtime.Slice:
		if x.Typ != nil {
			return x.Typ
		}
		var et *runtime.TypeDef
		if len(x.Elems()) > 0 {
			et = typeOfValue(e, x.Elems()[0])
		}
		return e.compositeTd(runtime.KindSlice, et)
	case *runtime.Map:
		if x.Typ != nil {
			return x.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindMap}
	case *runtime.Chan:
		if x.Typ != nil {
			return x.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindChan}
	case *runtime.Cell:
		// the slot's declared type is authoritative: `var v I` keeps the
		// interface typedef even when the slot currently holds nil.
		// The slot is not read then: a pointer can lead back to it.
		et := x.DeclaredTyp()
		if et == nil {
			et = typeOfValue(e, x.Value())
		}
		return e.pointerTd(et)
	case *runtime.FieldRef:
		// the declared field type comes from the owner's typedef
		var et *runtime.TypeDef
		if s := structOf(x.Base); s != nil && s.Def != nil {
			if fts := e.fieldTypes(s.Def); fts != nil {
				for i, fn := range s.Def.Fields {
					if fn == x.Name && i < len(fts) {
						et = fts[i]
						break
					}
				}
			}
		}
		if et == nil {
			if dv, ok := runtime.Deref(v); ok {
				et = typeOfValue(e, dv)
			}
		}
		return e.pointerTd(et)
	case *runtime.IndexRef:
		var et *runtime.TypeDef
		if s, ok := x.Base.(*runtime.Slice); ok && s.Typ != nil {
			et = e.elemOf(s.Typ)
		}
		if et == nil {
			if dv, ok := runtime.Deref(v); ok {
				et = typeOfValue(e, dv)
			}
		}
		return e.pointerTd(et)
	case *runtime.DerefRef:
		var et *runtime.TypeDef
		if dv, ok := runtime.Deref(v); ok {
			et = typeOfValue(e, dv)
		}
		return e.pointerTd(et)
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return e.funcTd(x)
	case *runtime.GoValue:
		if x.V == nil {
			return nil
		}
		if rv, ok := x.V.(*RValue); ok {
			return rv.staticTd()
		}
		if _, ok := x.V.(*RType); ok {
			return rtypeImplTd
		}
		name := reflect.TypeOf(x.V).String()
		if btd := runtime.BasicTypedef(name); btd != nil {
			return btd
		}
		return &runtime.TypeDef{Name: name, HostIdent: reflect.TypeOf(x.V)}
	case int64:
		return runtime.BasicTypedef("int")
	case float64:
		return runtime.BasicTypedef("float64")
	case string:
		return runtime.BasicTypedef("string")
	case bool:
		return runtime.BasicTypedef("bool")
	case *runtime.UConst:
		switch x.V.Kind() {
		case constant.Bool:
			return runtime.BasicTypedef("bool")
		case constant.String:
			return runtime.BasicTypedef("string")
		case constant.Float:
			return runtime.BasicTypedef("float64")
		case constant.Complex:
			return runtime.BasicTypedef("complex128")
		default:
			return runtime.BasicTypedef("int")
		}
	}
	if rv, ok := rawScalar(v); ok {
		if e.h.HostTwin != nil {
			if td := e.h.HostTwin(rv.Type()); td != nil {
				return td
			}
		}
		// named by the full package path like a bound typedef, so the type
		// is the one reflect.TypeOf gives the value itself.
		return &runtime.TypeDef{Name: rv.Type().PkgPath() + "." + rv.Type().Name(), Kind: runtime.KindNamedBasic,
			Anon: ast.NewIdent(rv.Kind().String()), HostScalar: rv.Interface()}
	}
	return nil
}

// rawScalar views v as a host scalar of a named type that a slot holds
// unboxed: the value of a bound constant (time.Second) or of arithmetic
// on one.
func rawScalar(v runtime.Value) (reflect.Value, bool) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || rv.Type().PkgPath() == "" {
		return reflect.Value{}, false
	}
	switch k := rv.Kind(); {
	case k >= reflect.Bool && k <= reflect.Complex128, k == reflect.String:
		return rv, true
	}
	return reflect.Value{}, false
}

// plainString returns the text of a host string of a named type
// (template.HTML), alone or tagged, and any other value unchanged.
func plainString(v runtime.Value) runtime.Value {
	if rv, ok := rawScalar(runtime.Unwrap(v)); ok && rv.Kind() == reflect.String {
		return rv.String()
	}
	return v
}

// pointerTd builds a *T typedef carrying its spelling — synthesized
// composites keep an Anon so they intern to the same RType as the
// equivalent declared type (and as a host *T).
func (e *Env) pointerTd(et *runtime.TypeDef) *runtime.TypeDef {
	td := &runtime.TypeDef{Kind: runtime.KindPointer, Elem: et}
	if et != nil {
		// the elem's package context lets display spellings requalify
		// the synthesized path-typed ident back to the declared name.
		td.Pkg, td.File = et.Pkg, et.File
		td.Anon = &ast.StarExpr{X: e.exprOf(et)}
		runtime.SetElemTag(td, nil)
	}
	return td
}

// compositeTd builds an element-composite typedef carrying its spelling
// for the same interning reason as pointerTd. Only slice is needed —
// map and chan without a declared typedef lack the rest of their shape.
func (e *Env) compositeTd(kind runtime.TypeKind, et *runtime.TypeDef) *runtime.TypeDef {
	td := &runtime.TypeDef{Kind: kind, Elem: et}
	if et != nil {
		td.Pkg, td.File = et.Pkg, et.File
		if kind == runtime.KindSlice {
			td.Anon = &ast.ArrayType{Elt: e.exprOf(et)}
			runtime.SetElemTag(td, nil)
		}
	}
	return td
}

// funcTd builds the dynamic typedef of a function value: its identity
// is the signature, spelled through the declaration's FuncType so two
// functions of the same signature intern to the same type.
func (e *Env) funcTd(v runtime.Value) *runtime.TypeDef {
	// the signature's named types resolve in the declaring package's
	// scope — `func F(p N)` resolves N through it.
	if td := runtime.FuncTypeOf(v); td != nil {
		return td
	}
	return &runtime.TypeDef{Kind: runtime.KindFunc}
}

// rtypeImpl is the reflect descriptor of the facade's concrete type —
// the analog of gc's unexported *rtype: Type() on a boxed reflect.Type
// reports it, so %T spells "*reflect.rtype" like gc. rtypeImplTd is the
// typedef spelling the same static type for script-typed boxes.
var rtypeImpl = reflect.TypeOf(reflect.TypeOf(0))
var rtypeImplTd = &runtime.TypeDef{Name: "*reflect.rtype", Kind: runtime.KindPointer}

// staticTd reports the static type of a value (for nested ValueOf).
func (v *RValue) staticTd() *runtime.TypeDef {
	if v.host() {
		return &runtime.TypeDef{Name: v.rv.Type().String()}
	}
	return v.td
}

// structOf unwraps a script value to its *runtime.Struct.
func structOf(v runtime.Value) *runtime.Struct {
	return runtime.StructOf(v)
}

// ---- reflect.Value methods ----

func (v *RValue) IsValid() bool {
	if v == nil {
		return false
	}
	return v.rv.IsValid() || v.val != nil
}

func (v *RValue) Kind() reflect.Kind {
	if v == nil || !v.IsValid() {
		return reflect.Invalid
	}
	if v.host() {
		return v.rv.Kind()
	}
	if k := v.e.kindOfTd(v.td); k != reflect.Invalid {
		return k
	}
	return kindOfValue(v.get())
}

// kindOfValue derives a kind from the dynamic value.
func kindOfValue(x runtime.Value) reflect.Kind {
	switch v := x.(type) {
	case *runtime.Named:
		return kindOfValue(v.V)
	case int64:
		return reflect.Int
	case float64:
		return reflect.Float64
	case string:
		return reflect.String
	case bool:
		return reflect.Bool
	case *runtime.Slice:
		return reflect.Slice
	case *runtime.Map:
		return reflect.Map
	case *runtime.Struct:
		return reflect.Struct
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return reflect.Ptr
	case *runtime.Chan:
		return reflect.Chan
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return reflect.Func
	case *runtime.UConst:
		// an untyped constant reads at its default type's kind
		switch v.V.Kind() {
		case constant.Bool:
			return reflect.Bool
		case constant.String:
			return reflect.String
		case constant.Int:
			if v.Rune {
				return reflect.Int32
			}
			return reflect.Int
		case constant.Float:
			return reflect.Float64
		case constant.Complex:
			return reflect.Complex128
		}
		return reflect.Invalid
	case *runtime.GoValue:
		if v.V == nil {
			return reflect.Invalid
		}
		return reflect.ValueOf(v.V).Kind()
	case *runtime.TypedNil:
		if v.Typ != nil {
			switch v.Typ.Kind {
			case runtime.KindPointer:
				return reflect.Ptr
			case runtime.KindSlice:
				return reflect.Slice
			case runtime.KindArray:
				return reflect.Array
			case runtime.KindMap:
				return reflect.Map
			case runtime.KindChan:
				return reflect.Chan
			case runtime.KindFunc:
				return reflect.Func
			case runtime.KindInterface:
				return reflect.Interface
			}
		}
		return reflect.Invalid
	case *runtime.IfaceNil:
		// the tag reads as its kind, like a TypedNil's: a
		// concrete tag is the boxed typed nil's kind, an
		// interface tag reads Interface.
		return kindOfValue(&runtime.TypedNil{Typ: v.Typ})
	}
	return reflect.Invalid
}

func (v *RValue) Type() *RType {
	v.mustValid("Type")
	if v.host() && !v.slot {
		rt := v.rv.Type()
		if v.rtSig != nil {
			rt = v.rtSig
		}
		// a host facade reports its API type — reflect.TypeOf(os.Stdout)
		// is *os.File, not the engine's wrapper, and assert/compare on
		// the RType sees the same identity (APITypeBox). An
		// interface-typed Value keeps its DECLARED type like Go:
		// FieldByName("Stdout").Type() is io.Writer even when the
		// stored value is a facade.
		if rt.Kind() != reflect.Interface && v.rv.CanInterface() {
			if at, ok := v.rv.Interface().(interface{ APIType() reflect.Type }); ok {
				rt = at.APIType()
			}
		}
		return v.e.hostTypeOf(rt)
	}
	// A boxed host object reports its real reflect.Type when the stamped
	// td only echoes the payload's type name — a bare td carries no
	// method set, so e.g. *bytes.Buffer would fail Implements checks
	// against fmt.Stringer. A td naming something else wins (a tagged
	// host box `var b bytes.Buffer` is GoValue{*bytes.Buffer} but types
	// as bytes.Buffer). A GoValue{*RValue} is not a host object — it is
	// the script repr of reflect.Value itself.
	if gv, ok := runtime.Unwrap(v.get()).(*runtime.GoValue); ok && gv.V != nil {
		switch gv.V.(type) {
		case *RValue:
			// script repr of reflect.Value itself — the td path
			// below reports the script type.
		case *RType:
			// a boxed facade reflect.Type answers the descriptor of
			// the facade's concrete type — gc's *reflect.rtype —
			// not the internal struct name.
			return v.e.hostTypeOf(rtypeImpl)
		default:
			rt := reflect.TypeOf(gv.V)
			if v.td == nil || v.td.Name == rt.String() {
				return v.e.hostTypeOf(rt)
			}
		}
	}
	td := v.td
	if td == nil || (td.Kind == runtime.KindFunc && td.Anon == nil) {
		// an intrinsic adapting a real Go func (strings.ToLower) has
		// no script signature: report the target's — text/template's
		// goodFunc reads NumIn/NumOut off FuncMap entries.
		if bf, ok := v.get().(*runtime.BuiltinFunc); ok && bf.Target != nil {
			return v.e.hostTypeOf(reflect.TypeOf(bf.Target))
		}
	}
	if td == nil {
		td = typeOfValue(v.e, v.get())
	}
	if td == nil {
		trap("minireflect: no type information for %T", v.get())
	}
	return v.e.rtypeOf(td)
}

func (v *RValue) Interface() any {
	v.mustValid("Interface")
	if v.ro {
		plain("reflect.Value.Interface: cannot return value obtained from unexported field or method")
	}
	return v.ifaceVal()
}

func (v *RValue) CanInterface() bool {
	// A zero Value panics here like Go, unlike CanAddr/CanSet which
	// answer false.
	v.mustValid("CanInterface")
	if v.host() && !v.rv.CanInterface() {
		return false
	}
	return !v.ro
}

func (v *RValue) Elem() *RValue {
	v.mustValid("Elem")
	if v.host() {
		switch v.rv.Kind() {
		case reflect.Ptr:
			if v.rv.CanInterface() {
				if rv, ok := hostPointee(v.rv.Interface()); ok {
					return v.e.wrapHost(v.vc, rv)
				}
			}
			return v.e.wrapHost(v.vc, v.rv.Elem())
		case reflect.Interface:
			return v.e.wrapHost(v.vc, v.rv.Elem())
		}
		trap("call of reflect.Value.Elem on %s Value", v.kindStr())
	}
	switch v.Kind() {
	case reflect.Ptr:
		// the pointer object is the cell/ref-view itself
		ptr := runtime.Unwrap(v.get())
		dv, ok := runtime.Deref(ptr)
		if !ok {
			if gv, isHost := ptr.(*runtime.GoValue); isHost {
				if rv, ok := hostPointee(gv.V); ok {
					ev := v.e.wrapHost(v.vc, rv)
					ev.ro = v.ro
					return ev
				}
			}
			// dereferencing a nil pointer value gives the invalid Value
			return &RValue{e: v.e, vc: v.vc}
		}
		// the pointee is addressable: writes go back through the ptr;
		// read-only provenance survives the deref like Go's flagRO —
		// verbatim, so an embed-only restriction stays embed-only and
		// an exported field below still clears it.
		return &RValue{e: v.e, vc: v.vc, val: dv, ref: ptr,
			td: v.e.elemOf(v.td), ro: v.ro, embedRO: v.embedRO}
	case reflect.Interface:
		d := v.get()
		if d == nil || d == runtime.NIL {
			return &RValue{e: v.e, vc: v.vc}
		}
		if runtime.IsNilIface(d) {
			// a nil interface has no dynamic type — Elem() on it is
			// the zero Value, and Interface()/Set() panic on use.
			return &RValue{e: v.e, vc: v.vc}
		}
		if bt := runtime.BoxedNilTyp(d); bt != nil {
			// an interface holding a typed nil: surface the
			// TypedNil shape — the accessor surface (Len, Index,
			// MapIndex, ...) dispatches on *runtime.TypedNil, the
			// same canonicalization valueOfValue performs.
			d = &runtime.TypedNil{Typ: bt}
		}
		if tn, isNil := d.(*runtime.TypedNil); isNil {
			// an interface holding a typed nil: Elem exposes the typed
			// nil's value like Go's v.Elem() on a non-nil interface
			return &RValue{e: v.e, vc: v.vc, val: tn, td: tn.Typ, ro: v.ro}
		}
		if gv, isHost := d.(*runtime.GoValue); isHost && gv.V != nil && !isFacade(reflect.TypeOf(gv.V)) {
			// what ValueOf(d) gives: the host value, not a script view of
			// it, which could not follow a host pointer.
			ev := v.e.valueOfValue(v.vc, d)
			ev.ro = v.ro
			return ev
		}
		return &RValue{e: v.e, vc: v.vc, val: d,
			td: typeOfValue(v.e, d), ro: v.ro}
	}
	trap("call of reflect.Value.Elem on %s Value", v.kindStr())
	return nil
}

func (v *RValue) Addr() *RValue {
	v.mustValid("Addr")
	if v.host() && !v.slot {
		if !v.rv.CanAddr() {
			plain("reflect.Value.Addr of unaddressable value")
		}
		w := v.e.wrapHost(v.vc, v.rv.Addr())
		w.ro, w.embedRO = v.ro, v.embedRO
		return w
	}
	if v.ref == nil {
		plain("reflect.Value.Addr of unaddressable value")
	}
	td := v.td
	if td == nil {
		// A view whose stamped type was lost upstream (e.g. a field
		// declared with a function-local type the package index cannot
		// see) is still addressable — recover the type from the value
		// like Type() does so MethodByName on the result sees methods.
		td = typeOfValue(v.e, v.get())
	}
	ptd := &runtime.TypeDef{Kind: runtime.KindPointer, Elem: td}
	if td != nil {
		ptd.Pkg, ptd.File = td.Pkg, td.File
	}
	// the ref-view object itself IS the pointer value
	w := v.e.wrap(v.vc, v.ref, nil, ptd)
	w.ro, w.embedRO = v.ro, v.embedRO
	return w
}

func (v *RValue) CanAddr() bool {
	if v.host() {
		return v.rv.CanAddr()
	}
	return v.ref != nil
}

func (v *RValue) CanSet() bool {
	if !v.IsValid() {
		return false
	}
	if v.host() {
		return v.rv.CanSet() && !v.ro
	}
	return v.ref != nil && !v.ro
}

// expectKind panics like Go's reflect when the value's kind is not one
// the accessor admits.
func (v *RValue) expectKind(name string, kinds ...reflect.Kind) {
	k := v.Kind()
	for _, kk := range kinds {
		if k == kk {
			return
		}
	}
	plain("reflect: call of reflect.Value.%s on %s Value", name, v.kindStr())
}

// mustBeExported panics like Go's method of that name: the reflect.Value
// method name may not use a value read through an unexported field.
func (v *RValue) mustBeExported(name string) {
	if v != nil && v.ro {
		trap("reflect.Value.%s using value obtained using unexported field", name)
	}
}

// mustBeExportedArg is [RValue.mustBeExported] for an argument of a function
// such as reflect.Copy, which go's panic does not name.
func (v *RValue) mustBeExportedArg() {
	if v.ro {
		trap("unknown method using value obtained using unexported field")
	}
}

// mustBeSettable checks Go's mustBeAssignable — the ro/unaddressable
// gates run before the kind gate in every scalar setter, and the panic
// names the caller's method, not Set.
func (v *RValue) mustBeSettable(name string) {
	v.mustBeExported(name)
	if v.ref == nil {
		trap("reflect.Value.%s using unaddressable value", name)
	}
}

func (v *RValue) IsNil() bool {
	v.mustValid("IsNil")
	if v.host() {
		switch v.rv.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map,
			reflect.Ptr, reflect.Slice, reflect.UnsafePointer:
			return v.rv.IsNil()
		}
		trap("call of reflect.Value.IsNil on %s Value", v.kindStr())
	}
	v.expectKind("IsNil", reflect.Chan, reflect.Func, reflect.Interface,
		reflect.Map, reflect.Ptr, reflect.Slice, reflect.UnsafePointer)
	// in the cell model a ref-view IS a pointer and is never nil; a nil
	// pointer value arrives as the TypedNil it stores.
	x := runtime.Unwrap(v.get())
	if v.Kind() == reflect.Interface {
		// IsNil on an interface asks about the interface itself: a
		// boxed typed nil (IfaceNil{*T}) is a NON-nil interface —
		// only a nil dynamic (untagged or interface-tagged) reports
		// true. text/template's indirect() reads exactly this.
		switch x := x.(type) {
		case nil, runtime.Nil:
			return true
		case *runtime.IfaceNil:
			return runtime.IsNilIface(x)
		}
		return false
	}
	switch x := x.(type) {
	case nil, runtime.Nil:
		return true
	case *runtime.TypedNil, *runtime.IfaceNil:
		return true
	case *runtime.GoValue:
		return x.V == nil
	}
	return false
}

func (v *RValue) IsZero() bool {
	// A non-nil slice or map is never zero even when empty, an array is
	// zero only when every element is, and the call panics on an invalid
	// Value.
	v.mustValid("IsZero")
	if v.host() {
		return v.rv.IsZero()
	}
	if v.Kind() == reflect.Interface {
		return v.IsNil() // whatever the value inside is
	}
	if rv, ok := v.hostStruct(); ok {
		return rv.IsZero()
	}
	x := v.get()
	switch t := x.(type) {
	case nil, runtime.Nil:
		return true
	case *runtime.TypedNil, *runtime.IfaceNil:
		return true
	case *runtime.Named:
		return v.e.wrap(v.vc, t.V, nil, v.td).IsZero()
	case int64:
		return t == 0
	case uint64:
		return t == 0
	case float64:
		return t == 0
	case string:
		return t == ""
	case bool:
		return !t
	case *runtime.Slice:
		if arrayTypeOf(t.Typ) != nil {
			for i := range t.Elems() {
				if !v.Index(i).IsZero() {
					return false
				}
			}
			return true
		}
		return false // a non-nil slice is never the zero value
	case *runtime.Map:
		return false // a non-nil map is never the zero value
	case *runtime.Struct:
		for i := range t.Fields {
			if !v.Field(i).IsZero() {
				return false
			}
		}
		return true
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return false
	case *runtime.UConst:
		// a typed constant's payload (time.Duration(0)) stays in the
		// constant domain.
		switch t.V.Kind() {
		case constant.Bool:
			return !constant.BoolVal(t.V)
		case constant.String:
			return constant.StringVal(t.V) == ""
		case constant.Unknown:
			return false
		}
		return constant.Sign(t.V) == 0
	}
	if p, _, ok := runtime.HostNamedPayload(x); ok {
		// a bound host scalar's payload is the host value itself
		// (Tag keeps time.Duration(0) as a real time.Duration).
		return reflect.ValueOf(p).IsZero()
	}
	switch k := v.Kind(); { // a boxed host number
	case reflect.Int <= k && k <= reflect.Int64:
		return v.Int() == 0
	case reflect.Uint <= k && k <= reflect.Uintptr:
		return v.Uint() == 0
	case k == reflect.Complex64 || k == reflect.Complex128:
		return v.Complex() == 0
	}
	return false
}

func (v *RValue) Field(i int) *RValue {
	v.mustValid("Field")
	if v.host() {
		rv := v.rv
		if rv.Kind() != reflect.Struct {
			// Go panics Field on a ptr — only Elem() first can
			// reach the pointee's fields.
			trap("call of reflect.Value.Field on %s Value", v.kindStr())
		}
		f := rv.Field(i)
		return &RValue{e: v.e, vc: v.vc, rv: f, ro: !f.CanInterface()}
	}
	// Field admits only a struct kind — structOf would happily deref a
	// pointer, but Go panics on *S values.
	if v.Kind() != reflect.Struct {
		trap("call of reflect.Value.Field on %s Value", v.kindStr())
	}
	s := structOf(v.get())
	if s == nil {
		if rv, ok := v.hostStruct(); ok {
			if x, ok := v.atomicValue(); ok && i == 0 {
				td := &runtime.TypeDef{Name: "any", Kind: runtime.KindInterface}
				return &RValue{e: v.e, vc: v.vc, val: x, td: td, ro: true}
			}
			f := v.e.wrapHost(v.vc, rv).Field(i)
			f.ro = f.ro || v.ro
			return f
		}
		trap("call of reflect.Value.Field on %s Value", v.kindStr())
	}
	if i < 0 || i >= len(s.Fields) {
		panic(&runtime.Panic{Value: "reflect: Field index out of range"})
	}
	def := s.Def
	var ftd *runtime.TypeDef
	if def != nil {
		if fts := v.e.fieldTypes(def); i < len(fts) {
			ftd = fts[i]
		}
	}
	name := ""
	if def != nil && i < len(def.Fields) {
		name = def.Fields[i]
	}
	unexported := name != "" && !isExported(name)
	embedded := false
	if def != nil {
		for _, ei := range def.EmbedIdx {
			if ei == i {
				embedded = true
				break
			}
		}
	}
	sticky := (v.ro && !v.embedRO) || (unexported && !embedded)
	ro := sticky || (unexported && embedded)
	var ref runtime.Value
	if v.ref != nil {
		// the field's location is the parent's, not this struct object:
		// a later Set through v replaces the storage wholesale (struct
		// assignment overwrites the same memory in Go), and a ref pinned
		// to the old object would write into a detached copy. An
		// unaddressable parent yields an unaddressable field — Go only
		// inherits addressability through Elem() of a pointer.
		ref = &runtime.FieldRef{Base: v.ref, Name: name}
	}
	return &RValue{
		e: v.e, vc: v.vc,
		val:     s.Fields[i],
		ref:     ref,
		td:      ftd,
		ro:      ro,
		embedRO: ro && !sticky,
	}
}

// hostPointee returns the variable a host pointer points at. The pointee
// of a type that stands in for a public one, such as the interpreter's own
// os.Stdout for an *os.File, is an empty value of the public type: the
// real one holds interpreter state.
func hostPointee(x any) (reflect.Value, bool) {
	rv := reflect.ValueOf(x)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return reflect.Value{}, false
	}
	if isFacade(rv.Type().Elem()) {
		api, ok := x.(interface{ APIType() reflect.Type })
		if !ok || api.APIType().Kind() != reflect.Pointer {
			return reflect.Value{}, false
		}
		return reflect.New(api.APIType().Elem()).Elem(), true
	}
	return rv.Elem(), true
}

// hostStruct views a host struct that a script variable holds, such as the
// time.Time in a field of a script struct. Its fields are addressable when
// v is and the variable owns the struct.
func (v *RValue) hostStruct() (reflect.Value, bool) {
	x := v.get()
	if gv, ok := runtime.Unwrap(x).(*runtime.GoValue); ok {
		if box, ok := gv.V.(atomicBox); ok && v.Kind() == reflect.Struct {
			return atomicStruct(box), true
		}
		if inner, ok := gv.V.(*RValue); ok {
			// a variable of type reflect.Value, viewed as ValueOf views it
			if !inner.IsValid() {
				return reflect.ValueOf(reflect.Value{}), true
			}
			return reflect.ValueOf(reflect.ValueOf(inner)), true
		}
	}
	if v.ref != nil && runtime.HostStructTagged(x) {
		if gv, ok := x.(*runtime.Named).V.(*runtime.GoValue); ok {
			if rv := reflect.ValueOf(gv.V); rv.Kind() == reflect.Pointer && rv.Elem().Kind() == reflect.Struct && !isFacade(rv.Type().Elem()) {
				return rv.Elem(), true
			}
		}
	}
	hs, ok := runtime.HostStructValue(x)
	if n, named := x.(*runtime.Named); named && !ok {
		// a conversion to a type that the script declares: T(t)
		if gv, isHost := n.V.(*runtime.GoValue); isHost && reflect.ValueOf(gv.V).Kind() == reflect.Struct {
			hs, ok = gv.V, true
		}
	}
	if !ok || isFacade(reflect.TypeOf(hs)) {
		return reflect.Value{}, false
	}
	return reflect.ValueOf(hs), true
}

func (v *RValue) NumField() int {
	v.mustValid("NumField")
	if v.host() {
		// like Field, NumField must be a struct kind directly —
		// rv.NumField fires Go's own kind panic.
		return v.rv.NumField()
	}
	// struct-of-pointers do not deref here — Go's NumField must be a
	// struct kind directly.
	if v.Kind() != reflect.Struct {
		trap("call of reflect.Value.NumField on %s Value", v.kindStr())
	}
	if s := structOf(v.get()); s != nil {
		return len(s.Fields)
	}
	if rv, ok := v.hostStruct(); ok {
		return rv.NumField()
	}
	trap("call of reflect.Value.NumField on %s Value", v.kindStr())
	return 0
}

// fieldByIndexWalk runs the shared embedded-path traversal of
// FieldByIndex and FieldByIndexErr: each step derefs a ptr-to-struct
// field before indexing into it. onNilPtr decides how a nil embedded
// pointer ends the walk — FieldByIndex panics, Err reports an error.
func (v *RValue) fieldByIndexWalk(idx []int, onNilPtr func(et *RType) (*RValue, error)) (*RValue, error) {
	cur := v
	for depth, i := range idx {
		if depth > 0 && cur.Kind() == reflect.Ptr {
			var et *RType
			if ct := cur.Type(); ct != nil {
				et = ct.Elem()
			}
			if et != nil && et.Kind() == reflect.Struct {
				ev := cur.Elem()
				if !ev.IsValid() {
					return onNilPtr(et)
				}
				cur = ev
			}
		}
		cur = cur.Field(i)
	}
	return cur, nil
}

func (v *RValue) FieldByIndex(idx []int) *RValue {
	if v.host() {
		f := v.rv.FieldByIndex(idx)
		ro := false
		if f.IsValid() {
			ro = !f.CanInterface()
		}
		return &RValue{e: v.e, vc: v.vc, rv: f, ro: ro}
	}
	// embedded traversal derefs a ptr-to-struct field between steps; a
	// nil embedded pointer dies on 'indirection through nil pointer to
	// embedded struct' like Go's FieldByIndex.
	cur, _ := v.fieldByIndexWalk(idx, func(et *RType) (*RValue, error) {
		panic(&runtime.Panic{Value: "reflect: indirection through nil pointer to embedded struct"})
	})
	return cur
}

func (v *RValue) FieldByIndexErr(idx []int) (*RValue, error) {
	// A nil embedded-pointer traversal is an error naming the pointed-at
	// struct type. A one-step index is just Field: its panic names Field,
	// like Go.
	if len(idx) == 1 {
		return v.Field(idx[0]), nil
	}
	if v.host() {
		f, err := v.rv.FieldByIndexErr(idx)
		if !f.IsValid() {
			return &RValue{e: v.e, vc: v.vc}, err
		}
		return &RValue{e: v.e, vc: v.vc, rv: f, ro: !f.CanInterface()}, err
	}
	if v.Kind() != reflect.Struct {
		trap("call of reflect.Value.FieldByIndexErr on %s Value", v.kindStr())
	}
	return v.fieldByIndexWalk(idx, func(et *RType) (*RValue, error) {
		return &RValue{e: v.e, vc: v.vc},
			errors.New("reflect: indirection through nil pointer to embedded struct field " + et.Name())
	})
}

func (v *RValue) FieldByName(name string) *RValue {
	v.mustValid("FieldByName")
	if v.host() {
		// no deref here either — FieldByName on a ptr dies on
		// 'call of reflect.Value.FieldByName on ptr Value'.
		f := v.rv.FieldByName(name)
		// a miss yields the zero Value — ro means nothing there and
		// CanInterface on a zero Value itself panics; only a live field
		// can carry the unexported flag.
		ro := false
		if f.IsValid() {
			ro = !f.CanInterface()
		}
		return &RValue{e: v.e, vc: v.vc, rv: f, ro: ro}
	}
	if v.Kind() != reflect.Struct {
		trap("call of reflect.Value.FieldByName on %s Value", v.kindStr())
	}
	if f, ok := v.Type().FieldByName(name); ok {
		return v.FieldByIndex(f.Index)
	}
	return &RValue{e: v.e, vc: v.vc}
}

func (v *RValue) FieldByNameFunc(match func(string) bool) *RValue {
	// Go routes through the receiver's type, so a non-struct dies on the
	// Type-level panic 'FieldByNameFunc of non-struct type X'.
	// Go's v.typ() yields a nil type on a zero Value and the
	// FieldByNameFunc walk derefs it — the observed panic is a raw
	// nil-pointer runtime error, not the usual 'on zero Value'.
	if !v.IsValid() {
		plain("runtime error: invalid memory address or nil pointer dereference")
	}
	if v.host() {
		f := v.rv.FieldByNameFunc(match)
		ro := false
		if f.IsValid() {
			ro = !f.CanInterface()
		}
		return &RValue{e: v.e, vc: v.vc, rv: f, ro: ro}
	}
	vt := v.Type()
	if vt == nil {
		trap("FieldByNameFunc of non-struct type %s", v.kindStr())
	}
	if f, ok := vt.FieldByNameFunc(match); ok {
		return v.FieldByIndex(f.Index)
	}
	return &RValue{e: v.e, vc: v.vc}
}

func (v *RValue) CanConvert(t *RType) bool {
	// Go's check is ConvertibleTo plus the runtime-dependent slice→array
	// and slice→*array length rules. A zero Value dies on the Type panic,
	// because Go reads v.Type() before anything else.
	vt := v.Type()
	if v.host() {
		if t != nil && t.rt != nil {
			return v.rv.CanConvert(t.rt)
		}
		return false
	}
	if t == nil || !vt.ConvertibleTo(t) {
		return false
	}
	switch {
	case vt.Kind() == reflect.Slice && t.Kind() == reflect.Array:
		if t.Len() > v.Len() {
			return false
		}
	case vt.Kind() == reflect.Slice && t.Kind() == reflect.Ptr &&
		t.Elem() != nil && t.Elem().Kind() == reflect.Array:
		if t.Elem().Len() > v.Len() {
			return false
		}
	}
	return true
}

func (v *RValue) Clear() {
	// Like Go 1.21: a slice's elements all go to the element zero (the
	// header's len stays), a map loses every entry. Go's kind gate is the
	// only check: there is no settability or read-only gate, so an
	// unaddressable slice still clears its backing and nil slice/map
	// receivers are no-ops.
	v.mustValid("Clear")
	if v.host() {
		v.rv.Clear()
		return
	}
	switch v.Kind() {
	case reflect.Slice:
		sl := v.sliceView()
		etd := v.e.elemOf(sl.Typ)
		if etd == nil {
			etd = v.e.elemOf(v.td)
		}
		// each element gets a fresh zero — sharing one across slots
		// would alias struct elements through the same pointer.
		for i := range sl.Elems() {
			sl.SetElem(int64(i), v.e.zeroOf(v.vc, etd))
		}
	case reflect.Map:
		if m, ok := runtime.Unwrap(v.get()).(*runtime.Map); ok {
			m.Clear()
		}
	default:
		trap("call of reflect.Value.Clear on %s Value", v.kindStr())
	}
}

func (v *RValue) CanInt() bool {
	// The zero Value reads kind Invalid and answers false like every
	// other Can* method.
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}

func (v *RValue) CanUint() bool {
	switch v.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32,
		reflect.Uint64, reflect.Uintptr:
		return true
	}
	return false
}

func (v *RValue) CanFloat() bool {
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func (v *RValue) CanComplex() bool {
	switch v.Kind() {
	case reflect.Complex64, reflect.Complex128:
		return true
	}
	return false
}

func (v *RValue) Len() int {
	v.mustValid("Len")
	if v.host() {
		return v.rv.Len()
	}
	switch x := plainString(v.get()).(type) {
	case *runtime.Slice:
		return int(x.Len())
	case *runtime.Map:
		return x.Len()
	case string:
		return len(x)
	case *runtime.Chan:
		return len(x.C)
	case *runtime.Named:
		return v.unwrap().Len()
	case runtime.Nil, *runtime.TypedNil:
		// a nil slice/map/chan reports 0 like Go
		switch v.Kind() {
		case reflect.Slice, reflect.Map, reflect.Chan:
			return 0
		}
	}
	trap("call of reflect.Value.Len on %s Value", v.kindStr())
	return 0
}

func (v *RValue) headerSlice(method string) *runtime.Slice {
	if s, ok := v.get().(*runtime.Slice); ok {
		return s
	}
	if tn, isNil := v.get().(*runtime.TypedNil); isNil && v.Kind() == reflect.Slice {
		return runtime.NewSlice(nil, tn.Typ)
	}
	trap("call of reflect.Value.%s on %s Value", method, v.kindStr())
	return nil
}

func (v *RValue) SetLen(n int) {
	// Shrinking shares the backing, growing past capacity panics. Script
	// slices carry cap in their Go backing.
	if v.host() {
		v.rv.SetLen(n)
		v.wrote()
		return
	}
	v.mustValid("SetLen")
	v.mustBeSettable("SetLen")
	if n2, isN := v.get().(*runtime.Named); isN {
		if s, ok := n2.V.(*runtime.Slice); ok {
			if n >= 0 && int64(n) <= s.Cap() {
				// keep the named tag on the resliced header
				v.set(&runtime.Named{Typ: n2.Typ, V: s.Reslice(0, int64(n), s.Cap(), s.Typ, false)})
				return
			}
		}
	}
	s := v.headerSlice("SetLen")
	if n < 0 || int64(n) > s.Cap() {
		trap("slice length out of range in SetLen")
	}
	v.set(s.Reslice(0, int64(n), s.Cap(), s.Typ, false))
}

func (v *RValue) SetCap(n int) {
	// Only the capacity changes (the length and the backing stay), so n
	// must lie in [len, cap].
	if v.host() {
		v.rv.SetCap(n)
		v.wrote()
		return
	}
	v.mustValid("SetCap")
	v.mustBeSettable("SetCap")
	if n2, isN := v.get().(*runtime.Named); isN {
		if s, ok := n2.V.(*runtime.Slice); ok {
			if int64(n) >= s.Len() && int64(n) <= s.Cap() {
				v.set(&runtime.Named{Typ: n2.Typ, V: s.Reslice(0, s.Len(), int64(n), s.Typ, true)})
				return
			}
			trap("slice capacity out of range in SetCap")
		}
	}
	s := v.headerSlice("SetCap")
	if int64(n) < s.Len() || int64(n) > s.Cap() {
		trap("slice capacity out of range in SetCap")
	}
	v.set(s.Reslice(0, s.Len(), int64(n), s.Typ, true))
}

func (v *RValue) Cap() int {
	v.mustValid("Cap")
	if v.host() {
		return v.rv.Cap()
	}
	switch x := v.get().(type) {
	case *runtime.Slice:
		return int(x.Cap())
	case *runtime.Chan:
		return cap(x.C)
	case *runtime.Named:
		return v.unwrap().Cap()
	case runtime.Nil, *runtime.TypedNil:
		switch v.Kind() {
		case reflect.Slice, reflect.Chan:
			return 0
		}
	}
	trap("call of reflect.Value.Cap on %s Value", v.kindStr())
	return 0
}

func (v *RValue) Index(i int) *RValue {
	v.mustValid("Index")
	if v.host() {
		if v.rv.Kind() == reflect.String {
			return &RValue{e: v.e, vc: v.vc, rv: v.rv.Index(i)}
		}
		rv := v.rv.Index(i)
		return &RValue{e: v.e, vc: v.vc, rv: rv, ro: v.ro || !rv.CanInterface()}
	}
	var etd *runtime.TypeDef
	if v.td != nil {
		etd = v.e.elemOf(v.td)
	}
	switch x := plainString(v.get()).(type) {
	case *runtime.Slice:
		if i < 0 || int64(i) >= x.Len() {
			if arrayTypeOf(x.Typ) != nil {
				panic(&runtime.Panic{Value: "reflect: array index out of range"})
			}
			panic(&runtime.Panic{Value: "reflect: slice index out of range"})
		}
		var ref runtime.Value
		if arrayTypeOf(x.Typ) != nil {
			// array elements are addressable only when the array is, and
			// they track the parent's location — array assignment
			// overwrites the same storage in Go.
			if v.ref != nil {
				ref = &runtime.IndexRef{Base: v.ref, Key: int64(i)}
			}
		} else {
			// slice elements are always addressable — they live in the
			// shared backing captured here, so a later reassignment of
			// the slice variable does not move the element's view.
			ref = &runtime.IndexRef{Base: x, Key: int64(i)}
		}
		return &RValue{e: v.e, vc: v.vc, val: x.Elem(int64(i)),
			ref: ref, td: etd, ro: v.ro}
	case string:
		if i < 0 || i >= len(x) {
			panic(&runtime.Panic{Value: "reflect: string index out of range"})
		}
		// the element is a byte — tag it so %T reads uint8 and
		// Interface() surfaces a typed byte, like a []uint8 element.
		// Index upgrades any read-only parent to sticky (v.flag.ro()).
		btd := runtime.BasicTypedef("uint8")
		return &RValue{e: v.e, vc: v.vc,
			val: runtime.Tag(btd, int64(x[i])), td: btd, ro: v.ro}
	case *runtime.Named:
		return v.unwrap().Index(i)
	case *runtime.TypedNil:
		if v.Kind() == reflect.Slice {
			panic(&runtime.Panic{Value: "reflect: slice index out of range"})
		}
	}
	trap("call of reflect.Value.Index on %s Value", v.kindStr())
	return nil
}

func (v *RValue) Slice(i, j int) *RValue {
	v.mustValid("Slice")
	if v.host() {
		return v.e.wrapHost(v.vc, v.rv.Slice(i, j))
	}
	switch s := plainString(v.get()).(type) {
	case string:
		if i < 0 || j > len(s) || i > j {
			plain("reflect.Value.Slice: string slice index out of bounds")
		}
		// Go keeps flagAddr on a sliced string: CanSet reports true
		// and Set writes the view's own header, leaving the parent
		// untouched — a detached cell models exactly that. (ref is an
		// interface: a nil *Cell would deref through get().)
		var ref runtime.Value
		if v.ref != nil {
			ref = &runtime.Cell{Elem: s[i:j]}
		}
		return &RValue{e: v.e, vc: v.vc, val: s[i:j], ref: ref, td: v.td, ro: v.ro}
	case *runtime.Slice:
		// an unaddressable array rejects Slice before the bounds are
		// ever looked at — Go checks addressability first.
		if at := arrayTypeOf(s.Typ); at != nil && v.ref == nil {
			plain("reflect.Value.Slice: slice of unaddressable array")
		}
		// Go bounds a reslice by capacity, not length — s[:1] can
		// grow back to cap(s).
		if i < 0 || int64(j) > s.Cap() || i > j {
			plain("reflect.Value.Slice: slice index out of bounds")
		}
		if at := arrayTypeOf(s.Typ); at != nil {
			// slicing an array borrows its storage, so the array must
			// be addressable — and the result is a slice type, not the
			// array's. The Anon keeps the []T spelling so the produced
			// type interns to the same RType as a script []T literal.
			st := &runtime.TypeDef{Kind: runtime.KindSlice, Elem: v.e.elemOf(s.Typ),
				Anon: &ast.ArrayType{Elt: at.Elt}}
			return &RValue{e: v.e, vc: v.vc,
				val: s.Reslice(int64(i), int64(j), s.Cap(), st, false), td: st, ro: v.ro}
		}
		return &RValue{e: v.e, vc: v.vc,
			val: s.Reslice(int64(i), int64(j), s.Cap(), s.Typ, false), td: v.td, ro: v.ro}
	case *runtime.Named:
		// named string/slice values view through the underlying like
		// every other kind-dispatched accessor. An addressable named
		// keeps settability the same way the string arm does — the
		// cell unwraps to the underlying value, never the Named
		// itself (a Named-typed ref would recurse back here).
		var ref runtime.Value
		if v.ref != nil {
			ref = &runtime.Cell{Elem: s.V}
		}
		nv := &RValue{e: v.e, vc: v.vc, val: s.V, ref: ref, td: v.td, ro: v.ro}
		r := nv.Slice(i, j)
		// the result stays the named type — Go reports
		// Type()=main.RStr and its method set survives the slice, so
		// re-tag unless the result already carries declared identity
		// (the TypedNil arm returns the same nil it sliced).
		if _, typed := r.val.(*runtime.TypedNil); !typed {
			r.val = &runtime.Named{Typ: s.Typ, V: runtime.Unwrap(r.val)}
		}
		return r
	case *runtime.TypedNil:
		if v.Kind() == reflect.Slice {
			if i == 0 && j == 0 {
				// a nil slice reslices to itself — s[:0] stays nil.
				return &RValue{e: v.e, vc: v.vc, val: s, td: v.td, ro: v.ro}
			}
			plain("reflect.Value.Slice: slice index out of bounds")
		}
	}
	trap("call of reflect.Value.Slice on %s Value", v.kindStr())
	return nil
}

func (v *RValue) Slice3(i, j, k int) *RValue {
	// The result has len j-i and cap k-i, so i <= j <= k <= cap. Strings
	// are not sliceable this way: only slices and addressable arrays,
	// matching the ValueError kind check.
	v.mustValid("Slice3")
	if v.host() {
		return v.e.wrapHost(v.vc, v.rv.Slice3(i, j, k))
	}
	switch s := v.get().(type) {
	case *runtime.Slice:
		// same addressability-before-bounds order as Slice.
		if at := arrayTypeOf(s.Typ); at != nil && v.ref == nil {
			plain("reflect.Value.Slice3: slice of unaddressable array")
		}
		if i < 0 || j < i || j > k || int64(k) > s.Cap() {
			plain("reflect.Value.Slice3: slice index out of bounds")
		}
		// the three-index Elems[i:j:k] clamps the view's cap to k-i —
		// reslicing the result stays bounded by k like Go.
		if at := arrayTypeOf(s.Typ); at != nil {
			st := &runtime.TypeDef{Kind: runtime.KindSlice, Elem: v.e.elemOf(s.Typ),
				Anon: &ast.ArrayType{Elt: at.Elt}}
			return &RValue{e: v.e, vc: v.vc,
				val: s.Reslice(int64(i), int64(j), int64(k), st, true), td: st, ro: v.ro}
		}
		return &RValue{e: v.e, vc: v.vc,
			val: s.Reslice(int64(i), int64(j), int64(k), s.Typ, true), td: v.td, ro: v.ro}
	case *runtime.Named:
		// named slices view through the underlying like Slice — and a
		// named string traps as a string, not a slice.
		var ref runtime.Value
		if v.ref != nil {
			ref = &runtime.Cell{Elem: s.V}
		}
		nv := &RValue{e: v.e, vc: v.vc, val: s.V, ref: ref, td: v.td, ro: v.ro}
		r := nv.Slice3(i, j, k)
		if _, typed := r.val.(*runtime.TypedNil); !typed {
			r.val = &runtime.Named{Typ: s.Typ, V: runtime.Unwrap(r.val)}
		}
		return r
	case *runtime.TypedNil:
		if v.Kind() == reflect.Slice {
			// a nil slice's cap is 0, so only the zero reslice fits.
			if i == 0 && j == 0 && k == 0 {
				return &RValue{e: v.e, vc: v.vc, val: s, td: v.td, ro: v.ro}
			}
			plain("reflect.Value.Slice3: slice index out of bounds")
		}
	}
	trap("call of reflect.Value.Slice3 on %s Value", v.kindStr())
	return nil
}

func (v *RValue) Grow(n int) {
	// Like Go 1.20: Go checks addressability before the slice kind, and
	// only the cap side of the header changes (len stays). The resulting
	// cap follows the runtime's growslice: nextslicecap picks the
	// unrounded cap, then the backing size rounds up to the malloc size
	// class holding that many elements (pointerful elements reserve an
	// 8-byte malloc header since go1.26).
	v.mustValid("Grow")
	if v.host() {
		v.rv.Grow(n)
		v.wrote()
		return
	}
	v.mustBeSettable("Grow")
	if v.Kind() != reflect.Slice {
		trap("call of reflect.Value.Grow on %s Value", v.kindStr())
	}
	// a nil slice grows like an empty one — the header's cap
	// rises and the value becomes a live (non-nil) slice.
	sl := v.sliceView()
	// Go judges the argument before the capacity math: a negative n
	// panics even when the slice could absorb it.
	if n < 0 {
		plain("reflect.Value.Grow: negative len")
	}
	if int(sl.Len())+n < 0 {
		plain("reflect.Value.Grow: slice overflow")
	}
	if bs, ok := sl.Bytes(); ok {
		if need := len(bs) + n; need > cap(bs) {
			newcap := v.roundedGrowCap(need, cap(bs), sl.Typ)
			grown := make([]byte, len(bs), newcap)
			copy(grown, bs)
			v.set(runtime.NewByteSlice(grown, sl.Typ))
		}
		return
	}
	if need := len(sl.Elems()) + n; need > cap(sl.Elems()) {
		newcap := v.roundedGrowCap(need, cap(sl.Elems()), sl.Typ)
		grown := make([]runtime.Value, len(sl.Elems()), newcap)
		copy(grown, sl.Elems())
		// the spare capacity holds element zeros, as Go's growslice
		// zero-initializes it: a later SetLen exposes these slots and
		// Index must read a valid zero, not an absent value.
		et := v.e.elemOf(sl.Typ)
		spare := grown[len(grown):newcap]
		for i := range spare {
			spare[i] = v.e.zeroOf(v.vc, et)
		}
		v.set(runtime.NewSlice(grown, sl.Typ))
	}
}

func (v *RValue) roundedGrowCap(need, oldcap int, td *runtime.TypeDef) int {
	newcap := nextSliceCap(need, oldcap)
	if esize, noscan, ok := v.e.elemLayout(td); ok {
		if esize == 0 {
			// zero-sized elements share zerobase: the runtime reports
			// cap == newLen.
			return need
		}
		if uintptr(newcap) > maxAlloc/esize {
			plain("growslice: len out of range")
		}
		newcap = int(roundupSize(uintptr(newcap)*esize, noscan) / esize)
	}
	return newcap
}

// nextSliceCap mirrors the runtime's nextslicecap: a need past double
// the old cap allocates the need directly, below 256 the cap doubles
// once, and at 256+ it grows by quarters until it covers need.
func nextSliceCap(need, oldCap int) int {
	newcap := oldCap
	if need > newcap+newcap {
		return need
	}
	if newcap < 256 {
		return newcap + newcap
	}
	for newcap < need {
		newcap += (newcap + 3*256) >> 2
	}
	return newcap
}

// maxAlloc is the runtime's addressable-allocation bound on amd64 —
// growslice panics when the requested bytes can't span it. The shift
// is sized per uintptr's width: 1<<48 on 64-bit, 1<<28 on 32-bit,
// whose uintptr can't spell the 64-bit bound.
const maxAlloc = uintptr(1) << (5*unsafe.Sizeof(uintptr(0)) + 8)

// addrOf is [runtime.AddrOf] with fakeAddr for a value that has no address
// of its own, such as an empty non-nil slice.
func addrOf(v runtime.Value) uintptr {
	if gv, ok := v.(*runtime.GoValue); ok {
		if t, ok := gv.V.(*RType); ok {
			// a reflect.Type is a pointer to the one descriptor of its type
			return uintptr(unsafe.Pointer(t))
		}
	}
	if p, ok := runtime.AddrOf(v); ok {
		return uintptr(p)
	}
	return fakeAddr
}

// fakeAddr is the nonzero "address" Pointer-family calls report for a
// live script value without one. The literal keeps the
// "minigo" bit pattern on 64-bit and truncates to its high word on a
// 32-bit uintptr.
const fakeAddr = uintptr(0x6d696e69676f >> ((8 - unsafe.Sizeof(uintptr(0))) * 8))

// sizeClassToSize is the runtime's malloc size-class table on amd64:
// the byte size mallocgc actually allocates for a small request.
var sizeClassToSize = [...]uint16{
	0, 8, 16, 24, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208,
	224, 240, 256, 288, 320, 352, 384, 416, 448, 480, 512, 576, 640, 704,
	768, 896, 1024, 1152, 1280, 1408, 1536, 1792, 2048, 2304, 2688, 3072,
	3200, 3456, 4096, 4864, 5376, 6144, 6528, 6784, 6912, 8192, 9472,
	9728, 10240, 10880, 12288, 13568, 14336, 16384, 18432, 19072, 20480,
	21760, 24576, 27264, 28672, 32768,
}

// roundupSize mirrors the runtime's roundupsize: requests up to the
// small-object bound land in the smallest covering size class — since
// go1.26 a pointerful object past 512 bytes also carries an 8-byte
// malloc header inside its class — and larger requests align to pages.
func roundupSize(size uintptr, noscan bool) uintptr {
	const (
		mallocHeaderSize       = 8
		minSizeForMallocHeader = 512 // goarch.PtrSize * goarch.PtrBits on amd64
		maxSmallSize           = 32768
		pageSize               = 4096
	)
	req := size
	if req <= maxSmallSize-mallocHeaderSize {
		if !noscan && req > minSizeForMallocHeader {
			req += mallocHeaderSize
		}
		// the runtime's two lookup tables just index the same sorted
		// class list — the answer is the smallest covering class.
		i := sort.Search(len(sizeClassToSize), func(i int) bool {
			return uintptr(sizeClassToSize[i]) >= req
		})
		return uintptr(sizeClassToSize[i]) - (req - size)
	}
	req += pageSize - 1
	if req < size {
		return size
	}
	return req &^ (pageSize - 1)
}

// elemLayout resolves a slice typedef's element layout for growslice:
// byte size and the noscan flag (true when elements contain no
// pointers). ok is false when the element type cannot be resolved —
// the caller then grows to the unrounded cap.
func (e *Env) elemLayout(td *runtime.TypeDef) (size uintptr, noscan bool, ok bool) {
	et := e.elemOf(td)
	if et == nil {
		return 0, false, false
	}
	rt := e.rtypeOf(et)
	return rt.sizeOf(), !rt.hasPointers(), true
}

func (v *RValue) MapIndex(k *RValue) *RValue {
	v.mustValid("MapIndex")
	if v.host() {
		// Go judges the map kind before marshalling the key — let
		// MapIndex raise its own 'call of reflect.Value.MapIndex on
		// X Value' instead of Type().Key()'s 'non-map type' panic.
		if v.rv.Kind() != reflect.Map {
			v.rv.MapIndex(v.rv)
		}
		if k.host() && k.rv.Type().AssignableTo(v.rv.Type().Key()) {
			// a key read out of an unexported map is usable here, though
			// not as an interface value
			return &RValue{e: v.e, vc: v.vc, rv: v.rv.MapIndex(k.rv), ro: v.ro}
		}
		kr, err := toHost(k.ifaceVal(), v.rv.Type().Key(), v.e)
		if err != nil {
			trap("reflect.Value.MapIndex: %s", err)
		}
		return &RValue{e: v.e, vc: v.vc, rv: v.rv.MapIndex(kr)}
	}
	// the key must be assignable to the map's declared key type — Go
	// reports `reflect.Value.MapIndex: value of type X is not
	// assignable to type Y` instead of a silent miss.
	if ktd := v.e.keyTdOf(v.td); ktd != nil {
		kt, xt := v.e.rtypeOf(ktd), k.Type()
		if xt != nil && !xt.AssignableTo(kt) {
			plain("reflect.Value.MapIndex: value of type %s is not assignable to type %s", xt.String(), kt.String())
		}
	}
	m, ok := runtime.Unwrap(v.get()).(*runtime.Map)
	if !ok {
		if _, isNil := v.get().(*runtime.TypedNil); isNil && v.Kind() == reflect.Map {
			// a nil map reads as empty: every key misses
			return &RValue{e: v.e, vc: v.vc}
		}
		if v.get() == runtime.NIL && v.Kind() == reflect.Map {
			return &RValue{e: v.e, vc: v.vc}
		}
		trap("call of reflect.Value.MapIndex on %s Value", v.kindStr())
	}
	var etd *runtime.TypeDef
	if v.td != nil {
		etd = v.e.elemOf(v.td)
	}
	// map values are copies in Go — the read detaches the stored value
	// and there is no ref-view, matching minigo's own map model
	// (IndexRef on a map writes nothing useful).
	if got, ok := m.Get(normVal(k.ifaceVal())); ok {
		w := v.e.wrap(v.vc, runtime.Copy(got), nil, etd)
		w.ro = v.ro || k.ro
		return w
	}
	return &RValue{e: v.e, vc: v.vc}
}

func (v *RValue) MapKeys() []*RValue {
	v.mustValid("MapKeys")
	if v.host() {
		out := v.e.wrapHostValues(v.vc, v.rv.MapKeys())
		for _, w := range out {
			w.ro = v.ro
		}
		return out
	}
	m, ok := runtime.Unwrap(v.get()).(*runtime.Map)
	if !ok {
		switch v.get().(type) {
		case runtime.Nil, *runtime.TypedNil:
			if v.Kind() == reflect.Map {
				return nil
			}
		}
		trap("call of reflect.Value.MapKeys on %s Value", v.kindStr())
	}
	var ktd *runtime.TypeDef
	if v.td != nil {
		ktd = v.e.keyTdOf(v.td)
	}
	out := make([]*RValue, 0, m.Len())
	display, _ := m.SnapshotKeys()
	for _, k := range display {
		w := v.e.wrap(v.vc, k, nil, ktd)
		w.ro = v.ro
		out = append(out, w)
	}
	return out
}

func (v *RValue) SetMapIndex(k, x *RValue) {
	v.mustValid("SetMapIndex")
	if v.Kind() == reflect.Map {
		v.mustBeExported("SetMapIndex")
		k.mustBeExported("SetMapIndex")
	}
	if v.host() {
		// same order as MapIndex: the kind check precedes the
		// key/value marshal.
		if v.rv.Kind() != reflect.Map {
			v.rv.SetMapIndex(v.rv, v.rv)
		}
		kr, err := toHost(k.ifaceVal(), v.rv.Type().Key(), v.e)
		if err != nil {
			trap("reflect.Value.SetMapIndex: %s", err)
		}
		if !x.IsValid() {
			v.rv.SetMapIndex(kr, reflect.Value{})
			return
		}
		xr, err := toHost(x.ifaceVal(), v.rv.Type().Elem(), v.e)
		if err != nil {
			trap("reflect.Value.SetMapIndex: %s", err)
		}
		v.rv.SetMapIndex(kr, xr)
		return
	}
	m, ok := runtime.Unwrap(v.get()).(*runtime.Map)
	nilMap := false
	if !ok {
		_, isNil := v.get().(*runtime.TypedNil)
		nilMap = (isNil || v.get() == runtime.NIL) && v.Kind() == reflect.Map
		if !nilMap {
			trap("call of reflect.Value.SetMapIndex on %s Value", v.kindStr())
		}
	}
	// key and value must be assignable to the map's declared types, like
	// Go's `reflect.Value.SetMapIndex: value of type string is not
	// assignable to type int` (no `reflect:` prefix) — and that check
	// still rules on a nil map: Go judges it before touching the
	// backing, while a delete there is a no-op.
	if ktd := v.e.keyTdOf(v.td); ktd != nil {
		kt, xt := v.e.rtypeOf(ktd), k.Type()
		if xt != nil && !xt.AssignableTo(kt) {
			plain("reflect.Value.SetMapIndex: value of type %s is not assignable to type %s", xt.String(), kt.String())
		}
	}
	x.mustBeExported("SetMapIndex")
	if !x.IsValid() {
		if m != nil {
			m.Delete(normVal(k.ifaceVal()))
		}
		return
	}
	if etd := v.e.elemOf(v.td); etd != nil {
		et, xt := v.e.rtypeOf(etd), x.Type()
		if xt != nil && !xt.AssignableTo(et) {
			plain("reflect.Value.SetMapIndex: value of type %s is not assignable to type %s", xt.String(), et.String())
		}
	}
	if nilMap {
		plain("assignment to entry in nil map")
	}
	var kt *RType
	if ktd := v.e.keyTdOf(v.td); ktd != nil {
		kt = v.e.rtypeOf(ktd)
	}
	m.Insert(k.slotVal(kt), x.slotVal(v.e.elemRType(v.td)))
}

func (v *RValue) MapRange() *MapIter {
	v.mustValid("MapRange")
	if v.host() {
		return &MapIter{e: v.e, vc: v.vc, hit: v.rv.MapRange(), ro: v.ro}
	}
	m, ok := runtime.Unwrap(v.get()).(*runtime.Map)
	if !ok {
		// a nil map is iterable — MapRange returns an already-exhausted
		// iterator (empty key snapshot), not a kind trap.
		if _, isNil := runtime.Unwrap(v.get()).(*runtime.TypedNil); isNil && v.Kind() == reflect.Map {
			return &MapIter{e: v.e, vc: v.vc}
		}
		trap("call of reflect.Value.MapRange on %s Value", v.kindStr())
	}
	// Snapshot the display and canonical keys: presence during
	// iteration probes Pairs by the stored canonical key —
	// re-canonicalizing a NaN key yields a fresh nonce, so Get(k)
	// would report every NaN entry as deleted (the VM's own map
	// iterator runs the same SnapshotKeys).
	keys, ckeys := m.SnapshotKeys()
	var ktd, etd *runtime.TypeDef
	if v.td != nil {
		ktd = v.e.keyTdOf(v.td)
		etd = v.e.elemOf(v.td)
	}
	return &MapIter{e: v.e, vc: v.vc, m: m, keys: keys, ckeys: ckeys, ktd: ktd, etd: etd, ro: v.ro}
}

// MapIter is minigo's reflect.MapIter.
type MapIter struct {
	e     *Env
	vc    runtime.VMCaller
	m     *runtime.Map
	keys  []runtime.Value
	ckeys []runtime.Value
	i     int
	ktd   *runtime.TypeDef
	etd   *runtime.TypeDef
	hit   *reflect.MapIter
	ro    bool // the map was obtained through an unexported field
}

// Next advances the iterator. For a script map, a key added during
// iteration is not visited.
func (it *MapIter) Next() bool {
	if it.hit != nil {
		return it.hit.Next()
	}
	for it.i+1 <= len(it.keys) {
		it.i++
		if _, ok := it.m.LookupCanonical(it.ckeys[it.i-1]); ok {
			return true
		}
	}
	it.i++ // past the end — Key/Value must trap like Go
	return false
}

func (it *MapIter) Key() *RValue {
	if it.hit != nil {
		w := it.e.wrapHost(it.vc, it.hit.Key())
		w.ro = it.ro
		return w
	}
	if it.i == 0 {
		plain("MapIter.Key called before Next")
	}
	if it.i > len(it.keys) {
		plain("MapIter.Key called on exhausted iterator")
	}
	w := it.e.wrap(it.vc, it.keys[it.i-1], nil, it.ktd)
	w.ro = it.ro
	return w
}

func (it *MapIter) Value() *RValue {
	if it.hit != nil {
		w := it.e.wrapHost(it.vc, it.hit.Value())
		w.ro = it.ro
		return w
	}
	if it.i == 0 {
		plain("MapIter.Value called before Next")
	}
	if it.i > len(it.keys) {
		plain("MapIter.Value called on exhausted iterator")
	}
	got, _ := it.m.LookupCanonical(it.ckeys[it.i-1])
	w := it.e.wrap(it.vc, runtime.Copy(got), nil, it.etd)
	w.ro = it.ro
	return w
}

func (it *MapIter) Reset(v *RValue) {
	if it.hit != nil {
		it.hit.Reset(v.rv)
		it.ro = v.ro
		return
	}
	nv := v.MapRange()
	*it = *nv
}

func (v *RValue) SetIterKey(it *MapIter) {
	v.setIter(it, func(it *MapIter) *RValue { return it.Key() }, "SetIterKey", "reflect.MapIter.SetKey")
}

func (v *RValue) SetIterValue(it *MapIter) {
	v.setIter(it, func(it *MapIter) *RValue { return it.Value() }, "SetIterValue", "reflect.MapIter.SetValue")
}

// setIter shares SetIterKey/SetIterValue: Go evaluates the iterator
// first — before Next the panic is `reflect: Value.<name> called
// before Next`, ahead of the target's settable check, and an
// unassignable element reports under `<mapName>:`.
func (v *RValue) setIter(it *MapIter, at func(*MapIter) *RValue, name, mapName string) {
	if it != nil && it.hit == nil {
		if it.i == 0 {
			plain("reflect: Value.%s called before Next", name)
		}
		if it.i > len(it.keys) {
			plain("reflect: Value.%s called on exhausted iterator", name)
		}
	}
	x := at(it)
	v.mustValid(name)
	if v.host() {
		v.Set(x)
		return
	}
	v.mustBeSettable(name)
	x.mustBeExported(name)
	if vt, xt := v.Type(), x.Type(); vt != nil && xt != nil && !xt.AssignableTo(vt) {
		plain("%s: value of type %s is not assignable to type %s", mapName, xt.String(), vt.String())
	}
	v.set(x.get())
}

// Seq returns reflect.Value.Seq's iterator as a script function value:
// a script can range over it or call it with a yield function.
func (v *RValue) Seq() runtime.Value {
	// Single-var ranging yields keys and indices like Go: ints 0..n-1
	// (converted to a named int type), slices/arrays/strings/ptr-to-arrays
	// the index, maps the key, chans each received element. The range
	// machinery's driveFuncIter feeds the same yield a direct call would.
	return v.seqOf("Seq", v.Type().CanSeq(), "iter.Seq[Value]", 1)
}

// Seq2 returns reflect.Value.Seq2's iterator as a script function value,
// like [RValue.Seq].
func (v *RValue) Seq2() runtime.Value {
	return v.seqOf("Seq2", v.Type().CanSeq2(), "iter.Seq2[Value, Value]", 2)
}

// seqOf builds Seq/Seq2's iterator function value: n is the arity the
// yield receives (1 for Seq, 2 for Seq2).
func (v *RValue) seqOf(name string, can bool, sig string, n int) runtime.Value {
	if !can {
		plain("reflect: %s cannot produce %s", v.Type(), sig)
	}
	return &runtime.BuiltinFunc{Name: "reflect.Value." + name, Typ: v.e.seqTypedef(n), Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%s expects a yield function", name)
		}
		err := v.driveSeq(vc, args[0], n)
		repanic(err)
		return nil, err
	}}
}

// seqTypedef is the type func(yield func(Value) bool), or that of a yield
// function with n parameters.
func (e *Env) seqTypedef(n int) *runtime.TypeDef {
	vtd := e.facadeTyp[reflect.TypeFor[reflect.Value]()]
	if vtd == nil {
		return nil
	}
	in := &ast.FieldList{}
	for range n {
		in.List = append(in.List, &ast.Field{Type: ast.NewIdent("Value")})
	}
	yield := &ast.FuncType{Params: in, Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("bool")}}}}
	return &runtime.TypeDef{
		Kind:  runtime.KindFunc,
		Anon:  &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Type: yield}}}},
		Binds: map[string]runtime.Value{"Value": vtd},
	}
}

// driveSeq pushes the iteration values Seq/Seq2 describe to the
// script yield function, stopping on the first false return. Func
// receivers invert control: the receiver itself is the producer and
// gets a yield that repackages its arguments into RValues — script
// producers via vc.Call, host producers through reflect.MakeFunc.
func (v *RValue) driveSeq(vc runtime.VMCaller, yield runtime.Value, n int) error {
	call := func(vals ...runtime.Value) (bool, error) {
		// yield args are boxed as host values: the loop variables of a
		// `for x := range v.Seq()` bind untyped, and only *GoValue
		// reaches selectMember's host-method dispatch — a bare RValue
		// would trap "select X on *minireflect.RValue" there.
		boxed := make([]runtime.Value, len(vals))
		for i, x := range vals {
			if rv, ok := x.(*RValue); ok {
				x = &runtime.GoValue{V: rv}
			}
			boxed[i] = x
		}
		r, err := vc.Call(yield, boxed)
		if err != nil {
			return false, err
		}
		b, _ := r.(bool)
		return b, nil
	}
	wrapIdx := func(i int) *RValue {
		return v.e.wrap(vc, int64(i), nil, nil)
	}
	if v.Kind() == reflect.Func {
		// the receiver is a func(yield) producer: give it a yield that
		// wraps each argument as an RValue and forwards to the script
		// yield, honoring its false.
		if v.host() {
			yieldT := v.rv.Type().In(0)
			rf := reflect.MakeFunc(yieldT, func(in []reflect.Value) []reflect.Value {
				vals := make([]runtime.Value, len(in))
				for i, a := range in {
					vals[i] = v.e.wrapHost(vc, a)
				}
				ok, err := call(vals...)
				if err != nil {
					panic(err)
				}
				return []reflect.Value{reflect.ValueOf(ok)}
			})
			v.rv.Call([]reflect.Value{rf})
			return nil
		}
		yieldT := v.Type().In(0)
		inner := &runtime.BuiltinFunc{Name: "yield", Fn: func(yc runtime.VMCaller, yargs []runtime.Value) (runtime.Value, error) {
			vals := make([]runtime.Value, len(yargs))
			for i, a := range yargs {
				var td *runtime.TypeDef // the declared type, which a nil needs
				if i < yieldT.NumIn() {
					td = yieldT.In(i).td
				}
				vals[i] = v.e.wrap(yc, materializeArg(yc, a, td), nil, td)
			}
			ok, err := call(vals...)
			if err != nil {
				return nil, err
			}
			return ok, nil
		}}
		_, err := vc.Call(v.get(), []runtime.Value{inner})
		return err
	}
	k := v.Kind()
	if k == reflect.Map {
		it := v.MapRange()
		for it.Next() {
			var ok bool
			var err error
			if n == 1 {
				ok, err = call(it.Key())
			} else {
				ok, err = call(it.Key(), it.Value())
			}
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}
		return nil
	}
	if n == 1 && k >= reflect.Int && k <= reflect.Uintptr {
		// integers range 0..v-1; a named int type yields converted
		// values like Go's rangeNum.
		var count int64
		if k >= reflect.Uint {
			count = int64(v.Uint())
		} else {
			count = v.Int()
		}
		for i := int64(0); i < count; i++ {
			iv := v.e.wrap(vc, i, nil, nil).Convert(v.Type())
			ok, err := call(iv)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}
		return nil
	}
	if n == 1 && k == reflect.Chan {
		for {
			x, ok := v.Recv()
			if !ok {
				return nil
			}
			cont, err := call(x)
			if err != nil {
				return err
			}
			if !cont {
				return nil
			}
		}
	}
	if k == reflect.String {
		// both arities walk runes: Seq yields each byte offset (which
		// skips multibyte continuations like Go's `for i := range s`),
		// Seq2 pairs it with the rune.
		for i, r := range v.String() {
			var ok bool
			var err error
			if n == 1 {
				ok, err = call(wrapIdx(i))
			} else {
				rtd := runtime.BasicTypedef("int32")
				ok, err = call(wrapIdx(i), &RValue{e: v.e, vc: vc,
					val: runtime.Tag(rtd, int64(r)), td: rtd})
			}
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}
		return nil
	}
	if k == reflect.Array || k == reflect.Slice ||
		(k == reflect.Ptr && v.Type().Elem().Kind() == reflect.Array) {
		arr := v
		if k == reflect.Ptr {
			arr = v.Elem()
		}
		for i := 0; i < arr.Len(); i++ {
			var ok bool
			var err error
			if n == 1 {
				ok, err = call(wrapIdx(i))
			} else {
				ok, err = call(wrapIdx(i), arr.Index(i))
			}
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}
		return nil
	}
	return fmt.Errorf("cannot produce iter.Seq%d", n)
}

// Fields returns reflect.Value.Fields' iterator as a script function
// value, like [RValue.Seq].
func (v *RValue) Fields() runtime.Value {
	t := v.Type()
	if t.Kind() != reflect.Struct {
		plain("reflect: Fields of non-struct type %s", t)
	}
	return &runtime.BuiltinFunc{Name: "reflect.Value.Fields", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Fields expects a yield function")
		}
		for i := 0; i < v.NumField(); i++ {
			f := &runtime.GoValue{V: t.Field(i)}
			x := &runtime.GoValue{V: v.Field(i)}
			r, err := vc.Call(args[0], []runtime.Value{f, x})
			if err != nil {
				return nil, err
			}
			if b, ok := r.(bool); !ok || !b {
				return nil, nil
			}
		}
		return nil, nil
	}}
}

// Methods returns reflect.Value.Methods' iterator as a script function
// value, like [RValue.Seq].
func (v *RValue) Methods() runtime.Value {
	t := v.Type()
	return &runtime.BuiltinFunc{Name: "reflect.Value.Methods", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Methods expects a yield function")
		}
		for i := 0; i < v.NumMethod(); i++ {
			m := &runtime.GoValue{V: t.Method(i)}
			f := &runtime.GoValue{V: v.Method(i)}
			r, err := vc.Call(args[0], []runtime.Value{m, f})
			if err != nil {
				return nil, err
			}
			if b, ok := r.(bool); !ok || !b {
				return nil, nil
			}
		}
		return nil, nil
	}}
}

// ---- scalar reads ----

func (v *RValue) Int() int64 {
	v.mustValid("Int")
	if v.host() {
		return v.rv.Int()
	}
	v.expectKind("Int", reflect.Int, reflect.Int8, reflect.Int16,
		reflect.Int32, reflect.Int64)
	switch x := v.get().(type) {
	case int64:
		return x
	case *runtime.Named:
		return intOf(x.V)
	case *runtime.UConst:
		return intOf(x)
	case *runtime.GoValue:
		if rv := reflect.ValueOf(x.V); rv.IsValid() && rv.Kind() >= reflect.Int && rv.Kind() <= reflect.Int64 {
			return rv.Int()
		}
	}
	if rv, ok := rawScalar(v.get()); ok && rv.CanInt() {
		return rv.Int()
	}
	trap("call of reflect.Value.Int on %s Value", v.kindStr())
	return 0
}

func (v *RValue) Uint() uint64 {
	v.mustValid("Uint")
	if v.host() {
		return v.rv.Uint()
	}
	v.expectKind("Uint", reflect.Uint, reflect.Uint8, reflect.Uint16,
		reflect.Uint32, reflect.Uint64, reflect.Uintptr)
	switch x := v.get().(type) {
	case int64:
		return uint64(x)
	case *runtime.Named:
		return uint64(intOf(runtime.FoldUint(x.V)))
	case *runtime.GoValue:
		if rv := reflect.ValueOf(x.V); rv.IsValid() && rv.Kind() >= reflect.Uint && rv.Kind() <= reflect.Uintptr {
			return rv.Uint()
		}
	}
	if rv, ok := rawScalar(v.get()); ok && rv.CanUint() {
		return rv.Uint()
	}
	trap("call of reflect.Value.Uint on %s Value", v.kindStr())
	return 0
}

func (v *RValue) Float() float64 {
	v.mustValid("Float")
	if v.host() {
		return v.rv.Float()
	}
	v.expectKind("Float", reflect.Float32, reflect.Float64)
	switch x := v.get().(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case *runtime.Named:
		if f, ok := runtime.Unwrap(x).(float64); ok {
			return f
		}
		return float64(intOf(x.V))
	case *runtime.GoValue:
		if rv := reflect.ValueOf(x.V); rv.IsValid() && (rv.Kind() == reflect.Float32 || rv.Kind() == reflect.Float64) {
			return rv.Float()
		}
	}
	if rv, ok := rawScalar(v.get()); ok && rv.CanFloat() {
		return rv.Float()
	}
	trap("call of reflect.Value.Float on %s Value", v.kindStr())
	return 0
}

func (v *RValue) Bool() bool {
	v.mustValid("Bool")
	if v.host() {
		return v.rv.Bool()
	}
	switch x := v.get().(type) {
	case bool:
		return x
	case *runtime.Named:
		if b, ok := runtime.Unwrap(x).(bool); ok {
			return b
		}
	case *runtime.UConst:
		if x.V.Kind() == constant.Bool {
			return constant.BoolVal(x.V)
		}
	}
	if rv, ok := rawScalar(v.get()); ok && rv.Kind() == reflect.Bool {
		return rv.Bool()
	}
	trap("call of reflect.Value.Bool on %s Value", v.kindStr())
	return false
}

// Loose is the result type of a facade method whose value has one type in Go
// and several here: Bytes of a reflect.Value answers a host []byte or a script
// slice. Unlike a result of type any, it does not make a variable bound to it
// an interface.
type Loose any

// Bytes returns a []byte for a host value and a *[runtime.Slice] for a
// script value. Like reflect, the result shares the original's elements,
// so writes through it reach the original.
func (v *RValue) Bytes() Loose {
	// This holds even for an unexported field's slice: Go's Bytes ignores
	// the read-only flag.
	v.mustValid("Bytes")
	if v.host() {
		return v.rv.Bytes()
	}
	// Go dispatches on the kind, not the payload's shape: slice and
	// array must carry a byte element (a named elem whose kind is
	// still uint8 passes), anything else is a bad call — so a nil
	// non-byte slice reports "non-byte slice" like any other.
	kind := v.Kind()
	if kind != reflect.Slice && kind != reflect.Array {
		trap("call of reflect.Value.Bytes on %s Value", v.kindStr())
		return nil
	}
	// a zero/nil Value of slice type (reflect.Zero) reads as an
	// empty header of the declared type.
	s := v.sliceView()
	et := v.e.elemOf(v.td)
	if et == nil {
		et = v.e.elemOf(s.Typ)
	}
	if et != nil && v.e.kindOfTd(et) != reflect.Uint8 {
		if kind == reflect.Array {
			plain("reflect.Value.Bytes of non-byte array")
		}
		plain("reflect.Value.Bytes of non-byte slice")
	}
	if kind == reflect.Array && !v.CanAddr() {
		plain("reflect.Value.Bytes of unaddressable byte array")
	}
	st := s.Typ
	if st == nil || et == nil || runtime.ByteTyp(v.e.peelAlias(et)) {
		// Go returns a []byte whatever the type of v is
		st = v.e.compositeTd(runtime.KindSlice, runtime.BasicTypedef("byte"))
	}
	if kind == reflect.Slice && v.IsNil() {
		return []byte(nil)
	}
	// elements of a named byte type keep it, and with it their slice does
	return runtime.ReheaderSlice(s, st)
}

func (v *RValue) String() string {
	if v == nil || !v.IsValid() {
		return "<invalid Value>"
	}
	if v.host() {
		return v.rv.String()
	}
	if s, ok := plainString(v.get()).(string); ok {
		return s
	}
	if n, ok := v.get().(*runtime.Named); ok {
		if s, ok := n.V.(string); ok {
			return s
		}
	}
	return fmt.Sprintf("<%s Value>", v.Type().String())
}

func (v *RValue) Complex() complex128 {
	v.mustValid("Complex")
	if v.host() {
		return v.rv.Complex()
	}
	if gv, ok := v.get().(*runtime.GoValue); ok {
		if rv := reflect.ValueOf(gv.V); rv.IsValid() && (rv.Kind() == reflect.Complex64 || rv.Kind() == reflect.Complex128) {
			return rv.Complex()
		}
	}
	if rv, ok := rawScalar(v.get()); ok && rv.CanComplex() {
		return rv.Complex()
	}
	trap("call of reflect.Value.Complex on %s Value", v.kindStr())
	return 0
}

// ---- writes ----

// set stores a script value through the ref-view.
func (v *RValue) set(val runtime.Value) {
	if v.ro {
		trap("reflect.Value.Set using value obtained using unexported field")
	}
	if v.ref == nil {
		trap("reflect.Value.Set using unaddressable value")
	}
	// struct assignment is a copy in Go
	if vc := v.vc; vc != nil {
		if _, isStruct := val.(*runtime.Struct); isStruct {
			if cp := vc.Copy(val); cp != nil {
				val = cp
			}
		}
	}
	if !runtime.SetRef(v.ref, v.tagged(val)) {
		trap("reflect.Value.Set: cannot assign to %s", v.kindStr())
	}
	v.val = val
}

// tagged restores a declared named-basic tag on stored scalars. The types
// whose values the engine keeps without a tag get none, or the stored value
// would not compare equal to one of the script's own.
func (v *RValue) tagged(val runtime.Value) runtime.Value {
	td := v.td
	if td == nil || td.Name == "" || td.Name == "error" {
		return val
	}
	if td.Pkg == nil && td.Spec == nil {
		switch td.Name {
		case "string", "int", "bool", "float64", "complex64", "complex128":
			return val
		}
	}
	switch td.Kind {
	case runtime.KindNamedBasic:
		// a variable of `type E any` holds the value with its own type
		if _, is := val.(*runtime.Named); !is && val != nil && val != runtime.NIL && v.e.kindOfTd(td) != reflect.Interface {
			return runtime.Tag(td, val)
		}
	}
	return val
}

func (v *RValue) Set(x *RValue) {
	// The source must be assignable to the target's declared type, like
	// `reflect.Set: value of type string is not assignable to type int`.
	v.mustValid("Set")
	if v.host() {
		// Go judges settability before marshalling the source — an
		// unaddressable target dies on 'using unaddressable value'
		// even when the source would not marshal. Let rv.Set deliver
		// that panic itself.
		if !v.rv.CanSet() {
			v.rv.Set(v.rv)
		}
		// the source gates mirror the script path: a zero Value dies
		// on 'on zero Value', a read through an unexported field on
		// 'using value obtained using unexported field' — both before
		// the source marshals.
		if x == nil || !x.IsValid() {
			trap("call of reflect.Value.Set on zero Value")
		}
		if x.ro {
			trap("reflect.Value.Set using value obtained using unexported field")
		}
		rv, err := toHost(x.ifaceVal(), v.rv.Type(), v.e)
		if err != nil {
			trap("reflect.Value.Set: %s", err)
		}
		v.rv.Set(rv)
		v.wrote()
		return
	}
	// Go's order: the target must be settable, then the source must be
	// a usable Value (`call of reflect.Value.Set on zero Value`) that
	// was not read through an unexported field (x.mustBeExported), and
	// only then is its assignability judged.
	v.mustBeSettable("Set")
	if x == nil || !x.IsValid() {
		trap("call of reflect.Value.Set on zero Value")
	}
	if x.ro {
		trap("reflect.Value.Set using value obtained using unexported field")
	}
	if vt, xt := v.Type(), x.Type(); vt != nil && xt != nil && !xt.AssignableTo(vt) {
		plain("reflect.Set: value of type %s is not assignable to type %s", xt.String(), vt.String())
	}
	// a tagged host box keeps its object identity across Set: Go's
	// (*p).Set(x) writes into the pointee, so the write must land
	// inside the boxed *T — storing a bare payload over the cell
	// would drop the pointer that the type's methods and aliases
	// live on. Only fires when the cell's box tag is the declared
	// type (an any-typed slot holding a box is a replacement, not a
	// pointee write).
	if cur, ok := v.get().(*runtime.Named); ok && cur.Typ != nil && cur.Typ == v.td && cur.Typ.HostNew != nil {
		if gv, ok := cur.V.(*runtime.GoValue); ok {
			if hv := reflect.ValueOf(gv.V); hv.IsValid() && hv.Kind() == reflect.Pointer && !hv.IsNil() {
				payload := x.ifaceVal()
				if nb, ok := payload.(*runtime.Named); ok {
					payload = nb.V
				}
				// a script box reads as its *T payload; the pointee
				// write needs the T inside it
				if pg, ok := payload.(*runtime.GoValue); ok {
					if pv := reflect.ValueOf(pg.V); pv.IsValid() && pv.Kind() == reflect.Pointer && !pv.IsNil() {
						payload = pv.Elem().Interface()
					}
				}
				xv, err := toHost(payload, hv.Type().Elem(), v.e)
				if err != nil {
					trap("reflect.Value.Set: %s", err)
				}
				hv.Elem().Set(xv)
				return
			}
		}
	}
	val := x.get()
	if x.host() {
		val = &runtime.GoValue{V: x.rv.Interface()}
	}
	v.set(x.typedAs(v.Type(), val))
}

// typedAs gives val, the value of v, the type t of the variable it is
// stored in: a []string stored in one of type L []string becomes an L.
func (v *RValue) typedAs(t *RType, val runtime.Value) runtime.Value {
	if t == nil || t.td == nil || v.vc == nil {
		return val
	}
	switch t.Kind() {
	case reflect.Func, reflect.Map, reflect.Chan, reflect.Struct, reflect.Slice, reflect.Array, reflect.Pointer:
	default:
		return val
	}
	if from := v.Type(); from == nil || from == t || from.key == t.key {
		return val
	}
	switch runtime.Unwrap(val).(type) {
	case runtime.Nil, *runtime.IfaceNil:
		return val
	}
	cv, err := v.vc.Convert(t.td, val)
	if err != nil {
		trap("cannot store a value of type %s as a %s: %s", v.Type().String(), t.String(), err)
	}
	return cv
}

func (v *RValue) SetZero() {
	// Same settability gates as Set; works on every kind, so there is no
	// type check on the way out.
	v.mustValid("SetZero")
	if v.host() {
		v.rv.SetZero()
		v.wrote()
		return
	}
	v.mustBeSettable("SetZero")
	// a tagged host box zeroes through its pointer like Set's pointee
	// write — the box keeps its identity, its contents go to zero.
	if cur, ok := v.get().(*runtime.Named); ok && cur.Typ != nil && cur.Typ == v.td && cur.Typ.HostNew != nil {
		if gv, ok := cur.V.(*runtime.GoValue); ok {
			if hv := reflect.ValueOf(gv.V); hv.IsValid() && hv.Kind() == reflect.Pointer && !hv.IsNil() {
				hv.Elem().SetZero()
				return
			}
		}
	}
	v.set(v.e.zeroOf(v.vc, v.td))
}

func (v *RValue) SetBool(b bool) {
	v.mustValid("SetBool")
	if v.host() {
		v.rv.SetBool(b)
		return
	}
	v.mustBeSettable("SetBool")
	v.expectKind("SetBool", reflect.Bool)
	v.set(b)
}

// truncInt cuts x to the width of the integer kind k, as storing into a
// variable of that kind does: SetInt(257) on an int8 stores 1.
func truncInt(k reflect.Kind, x int64) int64 {
	switch k {
	case reflect.Int8:
		return int64(int8(x))
	case reflect.Int16:
		return int64(int16(x))
	case reflect.Int32:
		return int64(int32(x))
	case reflect.Uint8:
		return int64(uint8(x))
	case reflect.Uint16:
		return int64(uint16(x))
	case reflect.Uint32:
		return int64(uint32(x))
	}
	return x
}

func (v *RValue) SetInt(x int64) {
	// Truncated to the declared width.
	v.mustValid("SetInt")
	if v.host() {
		v.rv.SetInt(x)
		return
	}
	v.mustBeSettable("SetInt")
	v.expectKind("SetInt", reflect.Int, reflect.Int8, reflect.Int16,
		reflect.Int32, reflect.Int64)
	v.set(truncInt(v.Kind(), x))
}

// sliceView resolves the *runtime.Slice a slice accessor reads — Named
// boxes unwrap to their payload — and a nil or non-slice value yields
// an empty header of the declared type. Grow and Bytes normalize their
// targets this way; SetLen/SetCap keep their own read since a non-slice
// Named must still trap rather than normalize.
func (v *RValue) sliceView() *runtime.Slice {
	s, _ := runtime.Unwrap(v.get()).(*runtime.Slice)
	if s == nil {
		s = &runtime.Slice{Typ: v.td}
	}
	return s
}

func (v *RValue) SetUint(x uint64) {
	// Kept as int64 in the script domain, truncated to the declared
	// width.
	v.mustValid("SetUint")
	if v.host() {
		v.rv.SetUint(x)
		return
	}
	v.mustBeSettable("SetUint")
	v.expectKind("SetUint", reflect.Uint, reflect.Uint8, reflect.Uint16,
		reflect.Uint32, reflect.Uint64, reflect.Uintptr)
	if n := truncInt(v.Kind(), int64(x)); n >= 0 {
		v.set(n)
		return
	}
	v.set(&runtime.GoValue{V: x})
}

func (v *RValue) SetFloat(x float64) {
	v.mustValid("SetFloat")
	if v.host() {
		v.rv.SetFloat(x)
		return
	}
	v.mustBeSettable("SetFloat")
	v.expectKind("SetFloat", reflect.Float32, reflect.Float64)
	if v.Kind() == reflect.Float32 {
		x = float64(float32(x))
	}
	v.set(x)
}

func (v *RValue) SetComplex(x complex128) {
	v.mustValid("SetComplex")
	if v.host() {
		v.rv.SetComplex(x)
		return
	}
	v.mustBeSettable("SetComplex")
	v.expectKind("SetComplex", reflect.Complex64, reflect.Complex128)
	if v.Kind() == reflect.Complex64 {
		v.set(&runtime.GoValue{V: complex64(x)})
		return
	}
	v.set(&runtime.GoValue{V: x})
}

func (v *RValue) SetString(x string) {
	v.mustValid("SetString")
	if v.host() {
		v.rv.SetString(x)
		return
	}
	v.mustBeSettable("SetString")
	v.expectKind("SetString", reflect.String)
	v.set(x)
}

func (v *RValue) SetBytes(x []byte) {
	v.mustValid("SetBytes")
	if v.host() {
		v.rv.SetBytes(x)
		v.wrote()
		return
	}
	// Go's order: settable first, then the slice kind, then the
	// []uint8-element gate — whose panic carries no `reflect:` prefix.
	v.mustBeSettable("SetBytes")
	if v.Kind() != reflect.Slice {
		trap("call of reflect.Value.SetBytes on %s Value", v.kindStr())
	}
	if et := v.e.elemOf(v.td); et == nil || v.e.kindOfTd(et) != reflect.Uint8 {
		plain("reflect.Value.SetBytes of non-byte slice")
	}
	// the written slice takes the slot's declared type — like Go, where
	// SetBytes stores a value of the field's type. A synthesised
	// anonymous typedef reads back as "slice" and rejects every []byte
	// target (struct literal, var), so only a missing static type falls
	// back to it.
	td := v.td
	if td == nil {
		td = &runtime.TypeDef{Kind: runtime.KindSlice, Elem: runtime.BasicTypedef("byte")}
	}
	if x == nil {
		v.set(&runtime.TypedNil{Typ: td})
		return
	}
	et := v.e.peelAlias(v.e.elemOf(td))
	if runtime.ByteTyp(et) {
		v.set(runtime.NewByteSlice(runtime.CloneBytes(x), td))
		return
	}
	elems := make([]runtime.Value, len(x))
	for i, b := range x {
		elems[i] = runtime.Tag(et, int64(b))
	}
	v.set(runtime.NewSlice(elems, td))
}

// SetLen is not part of reflect.Value — kept absent.

// ---- calls ----

// callMethodExpr dispatches a method expression's Func call on the
// concrete receiver — a facade override (EngineStdout.Write routing
// through env.Out) survives where In(0) is the facade's API type. The
// receiver still has to satisfy the declared In(0): (*bytes.Buffer).Len
// on a *strings.Reader falls through so the plain Call path panics on
// the type mismatch like Go's, instead of dispatching Reader.Len.
func (v *RValue) callMethodExpr(mt reflect.Type, in []*RValue) ([]*RValue, bool) {
	if v.mexpr == "" || len(in) == 0 {
		return nil, false
	}
	r := in[0]
	if r == nil || !r.rv.IsValid() || !r.rv.CanInterface() {
		return nil, false
	}
	if _, err := toHost(r.ifaceVal(), mt.In(0), v.e); err != nil {
		// a facade receiver spells its public API type — reflect.Value's
		// method expression takes the facade as reflect.Value, though
		// toHost cannot convert *RValue to the struct.
		if at, ok := r.ifaceVal().(interface{ APIType() reflect.Type }); !ok || at.APIType() != mt.In(0) {
			return nil, false
		}
	}
	dm := hostMethod(v.vc, r.rv, v.mexpr)
	if !dm.IsValid() {
		return nil, false
	}
	rest := make([]reflect.Value, len(in)-1)
	for i, a := range in[1:] {
		j := i + 1
		var pt reflect.Type
		if mt.IsVariadic() && j >= mt.NumIn()-1 {
			pt = mt.In(mt.NumIn() - 1).Elem()
		} else {
			pt = mt.In(j)
		}
		rv, err := toHost(a.ifaceVal(), pt, v.e)
		if err != nil {
			trap("reflect.Value.Call: %s", err)
		}
		rest[i] = rv
	}
	return v.e.wrapHostValues(v.vc, dm.Call(rest)), true
}

func (v *RValue) Call(in []*RValue) []*RValue {
	v.mustValid("Call")
	if v.Kind() == reflect.Func {
		v.mustBeExported("Call")
	}
	if v.host() {
		// Go checks the func kind before reading the signature — a
		// non-func receiver dies on 'call of reflect.Value.Call on
		// X Value', not on IsVariadic's 'non-func type' panic.
		if v.rv.Kind() != reflect.Func {
			v.rv.Call(nil)
		}
		args := make([]reflect.Value, len(in))
		mt := v.rv.Type()
		// Go reports arity before touching argument values — reading
		// mt.In(i) past NumIn dies as 'index out of range', not the
		// Call wording. Variadic accepts NumIn-1 or more.
		if n := mt.NumIn(); mt.IsVariadic() {
			if len(in) < n-1 {
				plain("reflect: Call with too few input arguments")
			}
		} else if len(in) < n {
			plain("reflect: Call with too few input arguments")
		} else if len(in) > n {
			plain("reflect: Call with too many input arguments")
		}
		if res, ok := v.callMethodExpr(mt, in); ok {
			return res
		}
		for i, a := range in {
			a.mustBeExported("Call")
			var pt reflect.Type
			if mt.IsVariadic() && i >= mt.NumIn()-1 {
				pt = mt.In(mt.NumIn() - 1).Elem()
			} else {
				pt = mt.In(i)
			}
			rv, err := toHost(a.ifaceVal(), pt, v.e)
			if err != nil {
				trap("reflect.Value.Call: %s", err)
			}
			args[i] = rv
		}
		return v.e.wrapHostValues(v.vc, v.rv.Call(args))
	}
	v.expectKind("Call", reflect.Func)
	// Go reports arity before touching argument values: `reflect: Call
	// with too few/too many input arguments`. The signature gates
	// precede the caller check — a vc-less Func Value (e.g.
	// Type.Method(i).Func) still panics on arity like Go.
	v.checkCallArgs(in, false)
	for _, a := range in {
		a.mustBeExported("Call")
	}

	if v.vc == nil {
		trap("minireflect: reflect.Value.Call needs a caller context")
	}

	args := make([]runtime.Value, len(in))
	for i, a := range in {
		if a == nil {
			args[i] = runtime.NIL
			continue
		}
		args[i] = a.slotVal(a.Type())
	}
	if isVariadicMakeFunc(v.get()) {
		// Call folds the extras into a fresh non-nil slice, like
		// reflect.MakeSlice(In(n-1), m, m) — also when m is zero, where a
		// direct call passes nil. The MakeFunc'd callee takes it whole.
		numIn, sliceTd := 0, (*runtime.TypeDef)(nil)
		if ft := v.callSig(); ft != nil && ft.Params != nil {
			if n, ell := numParams(ft); ell != nil {
				numIn = n
				if t := v.Type(); t != nil {
					if last := t.In(numIn - 1); last != nil {
						sliceTd = last.td
					}
				}
			}
		}
		// A MakeFunc'd func that crossed an `any` has no FuncType to
		// read the signature from — MakeFunc stores it on the builtin.
		if numIn == 0 {
			if bf, ok := runtime.Unwrap(v.get()).(*runtime.BuiltinFunc); ok && bf.VarIn > 0 {
				numIn, sliceTd = bf.VarIn, bf.VarSlice
			}
		}
		if numIn > 0 && len(args) >= numIn-1 {
			tail := append([]runtime.Value{}, args[numIn-1:]...)
			args = append(args[:numIn-1:numIn-1], &runtime.Spread{S: runtime.NewSlice(tail, sliceTd)})
		}
	}
	return v.invoke(args)
}

// isVariadicMakeFunc reports whether fn is a reflect.MakeFunc'd func
// with a variadic signature — the one callee that takes its variadic
// tail as a [runtime.Spread] marker (see [Env.makeFunc]).
func isVariadicMakeFunc(fn runtime.Value) bool {
	bf, ok := runtime.Unwrap(fn).(*runtime.BuiltinFunc)
	return ok && bf.Forwards && bf.Name == makeFuncName
}

// ForCall returns v as the receiver of a script's method call name made by
// vc. A reflect.Value can outlive the Call that built it — in a package
// variable, or as the Func of a Method — and its recorded caller then
// belongs to a process that has ended, so the methods that run script code
// use the process of the code calling them. Every other method keeps v
// itself, whose identity and state it may depend on.
func ForCall(v *RValue, name string, vc runtime.VMCaller) *RValue {
	if v == nil || vc == nil || (name != "Call" && name != "CallSlice") {
		return v
	}
	c := *v
	c.vc = vc
	return &c
}

// repanic raises err again when it is the panic of a function that the script
// passed. It crosses the call as an error wrapping *Panic, and Go lets the
// original value through.
func repanic(err error) {
	var p *runtime.Panic
	if errors.As(err, &p) {
		panic(p)
	}
	// A trap is no panic that the script may recover from, and one is
	// how runtime.Goexit and testing.T.FailNow leave their callers.
	var tr *runtime.Trap
	if errors.As(err, &tr) {
		panic(tr)
	}
}

// invoke calls the func Value's callee with the marshalled args and
// converts the result to Go's result arity.
func (v *RValue) invoke(args []runtime.Value) []*RValue {
	r, err := v.vc.Call(v.get(), args)
	if err != nil {
		repanic(err)
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.Value.Call: %s", err)})
	}
	return v.callOut(r)
}

// callOut marshals the callee's raw result into Go's result arity: the
// VM returns NIL for a void call, so the declared signature's result
// count decides how many RValues surface.
func (v *RValue) callOut(r runtime.Value) []*RValue {
	if ft := v.callSig(); ft != nil {
		n := 0
		if ft.Results != nil {
			for _, f := range ft.Results.List {
				if len(f.Names) > 0 {
					n += len(f.Names)
				} else {
					n++
				}
			}
		}
		if n == 0 {
			return nil
		}
	}
	if tup, ok := r.(*runtime.Tuple); ok {
		res := make([]*RValue, len(tup.Elems))
		for i, el := range tup.Elems {
			res[i] = v.outVal(i, el)
		}
		return res
	}
	return []*RValue{v.outVal(0, r)}
}

// outVal wraps the i'th result. A bare nil carries no dynamic type, so it
// takes the declared result type — Go's Call hands back a valid nil
// error/pointer Value (text/template's safeCall reads ret[1].IsNil()),
// never the zero Value.
func (v *RValue) outVal(i int, el runtime.Value) *RValue {
	bare := el == nil || el == runtime.NIL
	if in, ok := el.(*runtime.IfaceNil); ok && runtime.BoxedNilTyp(in) == nil {
		bare = true
	}
	if bare {
		if t := v.outType(i); t != nil {
			if t.rt != nil {
				return &RValue{e: v.e, vc: v.vc, rv: reflect.Zero(t.rt)}
			}
			if t.td != nil {
				return v.e.wrap(v.vc, v.e.zeroOf(v.vc, t.td), nil, t.td)
			}
		}
	}
	// Go's Call hands back Values whose Type is the DECLARED result
	// type: a func declared to return `error` yields an Interface-kind
	// Value even when the payload is a struct, so IsNil answers and
	// Elem reaches the dynamic value. typeOfValue(el) alone would
	// report the payload's concrete type (struct) instead.
	if t := v.outType(i); t != nil && t.td != nil {
		return v.e.wrap(v.vc, el, nil, t.td)
	}
	return v.e.wrap(v.vc, el, nil, typeOfValue(v.e, el))
}

// outType resolves the declared i'th result type, or nil when the
// signature cannot be resolved.
func (v *RValue) outType(i int) (t *RType) {
	defer func() {
		if recover() != nil {
			t = nil
		}
	}()
	ft := v.Type()
	if ft == nil || i >= ft.NumOut() {
		return nil
	}
	return ft.Out(i)
}

// checkCallArgs replays Go's arity and per-argument assignability
// gates for Call/CallSlice, so a bad call panics with `reflect: Call
// with too few input arguments` / `reflect: Call using X as type Y`
// before the callee runs.
func (v *RValue) checkCallArgs(in []*RValue, sliceMode bool) {
	ft := v.callSig()
	if ft == nil || ft.Params == nil {
		return
	}
	numIn, ell := numParams(ft)
	variadic := ell != nil
	name := "Call"
	if sliceMode {
		name = "CallSlice"
	}
	switch {
	case len(in) < numIn && (!variadic || len(in) < numIn-1 || sliceMode):
		plain("reflect: %s with too few input arguments", name)
	case len(in) > numIn && (!variadic || sliceMode):
		plain("reflect: %s with too many input arguments", name)
	}
	t := v.Type()
	if t == nil {
		return
	}
	for i, a := range in {
		var pt *RType
		switch {
		case sliceMode && i == numIn-1:
			pt = t.In(numIn - 1) // the whole []T tail param
		case variadic && !sliceMode && i >= numIn-1:
			if last := t.In(numIn - 1); last != nil {
				pt = last.Elem()
			}
		default:
			if i < numIn {
				pt = t.In(i)
			}
		}
		if a == nil || a.Type() == nil {
			plain("reflect: %s using zero Value argument", name)
		}
		if pt == nil {
			continue
		}
		if xt := a.Type(); xt != nil && !xt.AssignableTo(pt) {
			if variadic && !sliceMode && i >= numIn-1 {
				// Go packs the extras into the variadic slice itself and
				// words its failure differently from the fixed params.
				plain("reflect: cannot use %s as type %s in %s", xt.String(), pt.String(), name)
			}
			plain("reflect: %s using %s as type %s", name, xt.String(), pt.String())
		}
	}
}

// numParams counts a signature's input parameters — `a, b int` is two —
// and reports whether the last is a variadic ellipsis. Call and
// CallSlice gate their arity checks on the same count.
func numParams(ft *ast.FuncType) (numIn int, ell *ast.Ellipsis) {
	for _, f := range ft.Params.List {
		if n := len(f.Names); n > 0 {
			numIn += n
		} else {
			numIn++
		}
	}
	if n := len(ft.Params.List); n > 0 {
		ell, _ = ft.Params.List[n-1].Type.(*ast.Ellipsis)
	}
	return numIn, ell
}

// callSig finds the callee's reflect signature — the typedef's
// FuncType first (a Method Func's signature prepends the receiver,
// which the decl's own FuncType does not carry), then the function's
// own decl type for values that lost their typedef.
func (v *RValue) callSig() *ast.FuncType {
	if t := v.Type(); t != nil {
		if ft := funcSig(t); ft != nil {
			return ft
		}
	}
	var decl *ast.FuncDecl
	switch fn := v.get().(type) {
	case *runtime.Function:
		decl = fn.Decl
	case *runtime.Closure:
		if fn.Fn != nil {
			decl = fn.Fn.Decl
		}
	case *runtime.BoundMethod:
		if fn.Fn != nil {
			decl = fn.Fn.Decl
		}
	}
	if decl != nil && decl.Type != nil {
		return decl.Type
	}
	return nil
}

func (v *RValue) CallSlice(in []*RValue) []*RValue {
	// Go assigns the slice to the variadic parameter, so the script side
	// spreads its elements into the trailing args, mirroring `f(xs...)`.
	v.mustValid("CallSlice")
	if v.Kind() == reflect.Func {
		v.mustBeExported("CallSlice")
	}
	if v.host() {
		// same order as Call: the kind check precedes the
		// signature reads.
		if v.rv.Kind() != reflect.Func {
			v.rv.CallSlice(nil)
		}
		mt := v.rv.Type()
		// Go rejects a non-variadic callee before counting or
		// marshalling any args — In(-1) on a niladic signature
		// would panic 'index out of range' instead.
		if !mt.IsVariadic() {
			plain("reflect: CallSlice of non-variadic function")
		}
		args := make([]reflect.Value, len(in))
		for i, a := range in {
			a.mustBeExported("CallSlice")
			pt := mt.In(min(i, mt.NumIn()-1))
			rv, err := toHost(a.ifaceVal(), pt, v.e)
			if err != nil {
				trap("reflect.Value.CallSlice: %s", err)
			}
			args[i] = rv
		}
		return v.e.wrapHostValues(v.vc, v.rv.CallSlice(args))
	}
	v.expectKind("CallSlice", reflect.Func)
	// Go's gate order — variadic, exact arity (NumIn counts the
	// variadic slice as one), last-arg assignability — all signature
	// work precedes the caller check so vc-less Func Values panic
	// like Go.
	if ft := v.callSig(); ft != nil && ft.Params != nil {
		_, ell := numParams(ft)
		if ell == nil {

			trap("CallSlice of non-variadic function")
		}

	}
	v.checkCallArgs(in, true)
	for _, a := range in {
		a.mustBeExported("CallSlice")
	}
	if v.vc == nil {
		trap("minireflect: reflect.Value.CallSlice needs a caller context")
	}
	if len(in) == 0 {
		trap("CallSlice with empty input slice")
	}

	last := in[len(in)-1]
	last.mustValid("CallSlice")
	var s *runtime.Slice
	switch x := last.get().(type) {
	case *runtime.Slice:
		s = x
	case *runtime.Named:
		s, _ = x.V.(*runtime.Slice)
	}
	nilSlice := s == nil
	if nilSlice {
		if !last.IsNil() {
			trap("reflect.Value.CallSlice: last argument must be a slice")
		}
		// a nil slice spreads to no extra arguments
		s = &runtime.Slice{}
	}
	if isVariadicMakeFunc(v.get()) {
		// hand the slice over whole, as Go does: the callee's variadic
		// parameter aliases it (a nil one arrives as the nil it is, so
		// no marker rides along).
		args := make([]runtime.Value, len(in)-1, len(in))
		for i, a := range in[:len(in)-1] {
			args[i] = a.slotVal(a.Type())
		}
		if !nilSlice {
			args = append(args, &runtime.Spread{S: s})
		}
		return v.invoke(args)
	}
	spread := make([]*RValue, 0, len(in)-1+len(s.Elems()))
	spread = append(spread, in[:len(in)-1]...)
	for _, el := range s.Elems() {
		spread = append(spread, v.e.wrap(v.vc, el, nil, typeOfValue(v.e, el)))
	}
	return v.Call(spread)
}

func (v *RValue) Method(i int) *RValue {
	m := v.methodAt(i)
	m.ro = v != nil && v.ro
	return m
}

func (v *RValue) methodAt(i int) *RValue {
	v.mustValid("Method")
	if v.host() {
		if recv, api, facade := v.methodRecv(); facade {
			// enumeration order is the public type's method set —
			// the facade's own table lists helpers gc has no names
			// for (APIType &co), which would shift every index.
			name := api.Method(i).Name
			return v.e.wrapHost(v.vc, hostMethod(v.vc, recv, name))
		}
		if i >= 0 && i < v.rv.NumMethod() {
			return v.e.wrapHost(v.vc, hostMethod(v.vc, v.rv, v.rv.Type().Method(i).Name))
		}
		return v.e.wrapHost(v.vc, v.rv.Method(i))
	}
	if t := v.hostTyped(); t != nil {
		return v.methodByName(t.Method(i).Name)
	}
	names := exportedMethodNames(v.e.methodSet(v.td))
	if i < 0 || i >= len(names) {
		panic(&runtime.Panic{Value: "reflect: Method index out of range"})
	}
	return v.methodByName(names[i])
}

// methodRecv is the host Value a reflected method binds as its receiver.
// A Value-of-Value box holds the inner facade — gc binds the method to
// the *content* (the inner reflect.Value), so `IsValid` on a box of a
// zero Value answers false and `Int` on a box of an int answers 42.
// The facade's own methods implement exactly those semantics, so bind
// them on the facade rather than on the box that stores it.
func (v *RValue) methodRecv() (recv reflect.Value, api reflect.Type, facade bool) {
	if v.rv.Kind() == reflect.Interface {
		// an interface-typed box (`[]any{v}[0]`): gc enumerates the
		// interface's own method set — zero for any — and dispatches
		// on the concrete value, which reflect already does on v.rv.
		return v.rv, nil, false
	}
	// ifaceVal calls Interface(), which panics on a Value obtained from
	// an unexported host field — a method lookup there must still
	// answer (invalid), not trap.
	if v.rv.CanInterface() {
		switch fv := v.ifaceVal().(type) {
		case *RValue:
			return reflect.ValueOf(fv), fv.APIType(), true
		case *RType:
			return reflect.ValueOf(fv), fv.APIType(), true
		}
	}
	return v.rv, nil, false
}

// hostMethod returns the method name of recv as a script may call it.
func hostMethod(vc runtime.VMCaller, recv reflect.Value, name string) reflect.Value {
	if m := templatefiles.Method(recv, name, vc); m.IsValid() {
		return m
	}
	return recv.MethodByName(name)
}

func (v *RValue) NumMethod() int {
	v.mustValid("NumMethod")
	if v.host() {
		if _, api, facade := v.methodRecv(); facade {
			return api.NumMethod()
		}
		return v.rv.NumMethod()
	}
	if t := v.hostTyped(); t != nil {
		return t.NumMethod()
	}
	return len(exportedMethodNames(v.e.methodSet(v.td)))
}

// hostTyped returns the type of v when that has the methods of a host type
// although v is a script value: a pointer to a variable of a host type.
func (v *RValue) hostTyped() *RType {
	if t := v.Type(); t != nil && t.methodRT() != nil {
		return t
	}
	return nil
}

func (v *RValue) MethodByName(name string) *RValue {
	m := v.methodByName(name)
	m.ro = v != nil && v.ro
	return m
}

func (v *RValue) methodByName(name string) *RValue {
	// Binds through the caller's member dispatch; unexported members stay
	// invisible, like Go.
	v.mustValid("MethodByName")
	if v.host() {
		recv, _, _ := v.methodRecv()
		return v.e.wrapHost(v.vc, hostMethod(v.vc, recv, name))
	}
	if !ast.IsExported(name) {
		return &RValue{e: v.e, vc: v.vc}
	}
	if v.td != nil && v.td.Kind == runtime.KindInterface {
		// An interface-typed Value exposes only the interface's own
		// requirements — MethodByName filters through them like Go.
		inSet := false
		for _, n := range exportedMethodNames(v.e.methodSet(v.td)) {
			if n == name {
				inSet = true
				break
			}
		}
		if !inSet {
			return &RValue{e: v.e, vc: v.vc}
		}
		if v.IsNil() {
			// Method(i) forwards here — the panic spells "Method".
			panic(&runtime.Panic{Value: "reflect: Method on nil interface value"})
		}
	}
	if v.vc == nil {
		trap("minireflect: reflect.Value.MethodByName needs a caller context")
	}
	m, ok := v.vc.Member(v.get(), name)
	if !ok && v.td != nil && v.td.Spec != nil {
		// a detached storage cell (e.g. Slice of an addressable
		// named string) stores the bare underlying value, and get()
		// derefs through it — the declared typedef still knows the
		// method set, so retry on a re-tagged value.
		m, ok = v.vc.Member(runtime.Tag(v.td, v.get()), name)
	}
	if !ok {
		return &RValue{e: v.e, vc: v.vc}
	}
	// Member is the generic selector — it also returns FIELDS, which the
	// method set never contains (text/template probes MethodByName
	// before FieldByName, so a plain field must not bind). Check the
	// winning member's kind rather than the field list: the selector
	// already applies Go's shallowest-depth rule, so a declared method
	// beats a promoted field of the same name while a field that wins
	// resolution still masks a promoted method.
	switch m := m.(type) {
	case *runtime.BoundMethod:
		// a script method — always a member of the method set
	case *runtime.BuiltinFunc:
		// a host member binding carries Method only when it adapts a
		// real method (a plain builtin or a func-valued field does not)
		if m.Method == nil && m.NilEmbed == nil {
			return &RValue{e: v.e, vc: v.vc}
		}
	default:
		return &RValue{e: v.e, vc: v.vc}
	}
	// Type() of a bound method value reports the signature with the
	// receiver consumed — func() int for T{}.M — which the member's own
	// typedef already spells.
	return v.e.wrap(v.vc, m, nil, typeOfValue(v.e, m))
}

// ---- conversions / misc ----

func (v *RValue) Convert(t *RType) *RValue {
	if !v.IsValid() {
		// Go's Convert dereferences the source type before any
		// validity gate, so a zero Value dies as a nil pointer
		// dereference rather than "call of ... on zero Value".
		panic(runtime.NilDerefPanic())
	}
	if t == nil {
		trap("reflect.Value.Convert to nil type")
	}
	if t.rt != nil {
		rv, err := toHost(v.ifaceVal(), t.rt, v.e)
		if err != nil {
			trap("reflect.Value.Convert: %s", err)
		}
		cv := rv.Convert(t.rt)
		if hostSliceType(t.td) != nil {
			out := v.e.wrap(v.vc, runtime.Tag(t.td, &runtime.GoValue{V: cv.Interface()}), nil, t.td)
			out.ro = v.ro
			return out
		}
		return &RValue{e: v.e, vc: v.vc, rv: cv, ro: v.ro || !cv.CanInterface()}
	}
	if st := v.Type(); st != nil && !st.ConvertibleTo(t) {
		plain("reflect.Value.Convert: value of type %s cannot be converted to type %s",
			st.String(), t.String())
	}
	if v.host() && v.Type() == t && v.rv.CanInterface() {
		// already of type t; the result is a copy, so not addressable
		return &RValue{e: v.e, vc: v.vc, rv: reflect.ValueOf(v.rv.Interface()), ro: v.ro}
	}
	k := t.Kind()
	var out runtime.Value
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Uintptr:
		// permissive read — a float or unsigned source converts too,
		// where the Int/Uint accessors would (correctly) kind-gate
		switch x := v.get().(type) {
		case float64:
			out = int64(x)
		case *runtime.Named:
			if f, ok := x.V.(float64); ok {
				out = int64(f)
			} else {
				out = v.convInt()
			}
		default:
			out = v.convInt()
		}
	case reflect.Float32, reflect.Float64:
		switch sk := v.Kind(); {
		case reflect.Uint <= sk && sk <= reflect.Uintptr:
			out = float64(v.Uint())
		case reflect.Int <= sk && sk <= reflect.Int64:
			out = float64(v.Int())
		default:
			out = v.Float()
		}
		if k == reflect.Float32 {
			out = float64(float32(out.(float64)))
		}
	case reflect.String:
		// Convert produces a string, it does not format: a []byte/[]rune
		// decodes to its contents and an integer to a one-rune string.
		asRunes := false
		if st := v.Type(); st.Kind() == reflect.Slice {
			if et := st.Elem(); et != nil && et.Kind() == reflect.Int32 {
				// a rune element appends the rune (UTF-8 encoded), not a byte
				asRunes = true
			}
		}
		writeElems := func(sb *strings.Builder, elems []runtime.Value) {
			for _, el := range elems {
				if asRunes {
					sb.WriteRune(rune(intOf(el)))
				} else {
					sb.WriteByte(byte(intOf(el)))
				}
			}
		}
		switch x := plainString(v.get()).(type) {
		case *runtime.Slice:
			var sb strings.Builder
			writeElems(&sb, x.Elems())
			out = sb.String()
		case *runtime.Named:
			if s, ok := x.V.(*runtime.Slice); ok {
				var sb strings.Builder
				writeElems(&sb, s.Elems())
				out = sb.String()
			} else if s, ok := x.V.(string); ok {
				out = s
			} else {
				out = string(rune(v.convInt()))
			}
		case string:
			out = x
		default:
			if k := v.Kind(); k >= reflect.Int && k <= reflect.Uintptr {
				out = string(rune(v.convInt()))
			} else {
				out = v.String()
			}
		}
	case reflect.Bool:
		out = v.Bool()
	case reflect.Complex64:
		out = &runtime.GoValue{V: complex64(v.Complex())}
	case reflect.Complex128:
		out = &runtime.GoValue{V: v.Complex()}
	case reflect.Slice:
		if v.Kind() == reflect.String {
			var s *runtime.Slice
			if et := t.Elem(); et != nil && et.Kind() == reflect.Int32 {
				s = strToRunes(v.String())
			} else {
				s = strToBytes(v.String())
			}
			// the result keeps the target's declared type so a named
			// slice type (`type RS []rune`, `[]R` with `type R rune`)
			// survives Interface()/type assertions — and the elements
			// ride the target's element tag so an element read assigns
			// to a declared `Octet`/`R` slot.
			if t.td != nil {
				s.Typ = t.td
				// an alias element (`type B = byte`) is the same type
				// as its spelling — tag with the peeled typedef so the
				// elements DeepEqual a plain `[]byte`. A defined byte
				// element (type Octet byte) cannot ride the compact
				// representation, whose reads always carry the byte tag.
				if etd := v.e.peelAlias(v.e.elemOf(t.td)); etd != nil && !runtime.TypIdenticalStrict(etd, runtime.BasicTypedef("byte")) {
					elems := s.Elems()
					for i, e := range elems {
						elems[i] = runtime.Tag(etd, runtime.Unwrap(e))
					}
					s = runtime.NewSlice(elems, t.td)
				}
			}
			out = s
		} else {
			out = v.get()
		}
	case reflect.Array:
		if v.Kind() == reflect.Slice {
			// slice -> array copies the first N elements into fresh
			// storage — the result does not alias the source backing.
			sv := v.sliceView()
			n := t.Len()
			if sv.Len() < int64(n) {
				plain("reflect: cannot convert slice with length %d to array with length %d", sv.Len(), n)
			}
			if bs, ok := sv.Bytes(); ok {
				out = runtime.NewByteSlice(runtime.CloneBytes(bs[:n]), t.td)
			} else {
				out = runtime.NewSlice(append([]runtime.Value{}, sv.Elems()[:n]...), t.td)
			}
		} else {
			out = v.get()
		}
	case reflect.Ptr:
		if v.Kind() == reflect.Slice && t.Elem() != nil && t.Elem().Kind() == reflect.Array {
			// slice -> *array points at the first N elements of the
			// live backing — writes through the pointer reach the
			// slice like Go's conversion.
			sv := v.sliceView()
			n := t.Elem().Len()
			if sv.Len() < int64(n) {
				plain("reflect: cannot convert slice with length %d to pointer to array with length %d", sv.Len(), n)
			}
			out = &runtime.Cell{Elem: sv.Reslice(0, int64(n), int64(n), t.Elem().td, true)}
		} else {
			out = v.get()
		}
	case reflect.Struct:
		out = v.get()
		if v.host() && v.rv.CanInterface() {
			out = &runtime.GoValue{V: v.rv.Interface()}
		}
	default:
		out = v.get()
	}
	if k == reflect.Interface {
		out = v.get()
		if v.host() {
			out = normVal(v.ifaceVal())
		}
	}
	ntd := t.td
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		// the target's width truncates, as T(x) does
		if v.vc != nil && ntd != nil {
			src := out
			if sk := v.Kind(); sk == reflect.Float32 || sk == reflect.Float64 {
				src = v.Float()
			}
			cv, err := v.vc.Convert(ntd, src)
			if err != nil {
				trap("reflect.Value.Convert: %s", err)
			}
			return &RValue{e: v.e, vc: v.vc, val: cv, td: ntd, ro: v.ro}
		}
	case reflect.Func, reflect.Map, reflect.Chan, reflect.Struct, reflect.Slice,
		reflect.Array, reflect.Pointer:
		// a composite carries its type itself, so the target's has to be
		// put on it, as T(x) does
		if v.vc != nil && ntd != nil {
			cv, err := v.vc.Convert(ntd, out)
			if err != nil {
				trap("reflect.Value.Convert: %s", err)
			}
			out = cv
		}
	}
	if ntd != nil && k != reflect.Interface {
		if n, ok := out.(*runtime.Named); ok && n.Typ != ntd && ntd.Name != "" && ntd.Kind == runtime.KindNamedBasic {
			out = n.V
		}
		out = (&RValue{td: ntd}).tagged(out)
	}
	// the read-only flag is sticky through Convert like Go's flagRO —
	// an unexported-field value converts to an unexportable value.
	return &RValue{e: v.e, vc: v.vc, val: out, td: ntd, ro: v.ro}
}

// convInt reads an integer permissively for Convert — unlike Int it
// accepts either signedness, since a conversion rather than an
// accessor read is being performed.
func (v *RValue) convInt() int64 {
	if k := v.Kind(); k >= reflect.Uint && k <= reflect.Uintptr {
		return int64(v.Uint())
	}
	return v.Int()
}

// Comparable reports whether comparing the value with one of its type cannot
// panic, which for an interface depends on what it holds.
func (v *RValue) Comparable() bool {
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Interface:
		return v.IsNil() || v.Elem().Comparable()
	case reflect.Array:
		switch v.Type().Elem().Kind() {
		case reflect.Interface, reflect.Array, reflect.Struct:
			for i := range v.Len() {
				if !v.Index(i).Comparable() {
					return false
				}
			}
			return true
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if !v.Field(i).Comparable() {
				return false
			}
		}
		return true
	}
	return v.Type().Comparable()
}

func (v *RValue) Equal(u *RValue) bool {
	// Mismatched types report false before the comparability check,
	// same-typed uncomparable values panic, and two invalid Values compare
	// equal. Same type delegates to value equality.
	vok := v != nil && v.IsValid()
	uok := u != nil && u.IsValid()
	if !vok || !uok {
		return vok == uok
	}
	if v.host() && u.host() {
		return v.rv.Equal(u.rv)
	}
	vt, ut := v.Type(), u.Type()
	if vt != ut {
		return false // reflect's Equal needs identical types — checked first
	}
	if vt != nil && !vt.Comparable() {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.Value.Equal: values of type %s are not comparable", vt.String())})
	}
	return valueEqual(v.ifaceVal(), u.ifaceVal(), 0)
}

// Pointer differs from reflect for script values: no real address
// exists, so it reports a fixed nonzero value for a non-nil pointer
// (or non-empty string) and 0 for a nil one.
func (v *RValue) Pointer() uintptr {
	v.mustValid("Pointer")
	if v.host() {
		return v.rv.Pointer()
	}
	switch v.Kind() {
	case reflect.String:
		// the string-data pointer: empty reads 0, non-empty nonzero.
		if s, ok := runtime.Unwrap(runtime.Unwrap(v.get())).(string); ok && s == "" {
			return 0
		}
		return fakeAddr
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Ptr,
		reflect.Slice, reflect.UnsafePointer:
		if v.IsNil() {
			return 0
		}
		if v.symbol != "" {
			return uintptr(runtime.WrapperAddr(v.method, v.symbol))
		}
		if v.Kind() == reflect.Pointer {
			// the address converts back, as one from UnsafeAddr does
			if pt, ok := v.vc.(pointerTable); ok {
				if addr, ok := pt.PointerAddr(v.get()); ok {
					return uintptr(addr)
				}
			}
		}
		return addrOf(v.get())
	}
	trap("call of reflect.Value.Pointer on %s Value", v.kindStr())
	return 0
}

// UnsafePointer returns an unsafe.Pointer that equals another one exactly when
// go's would. It converts back to a pointer for a pointer or a slice; for a
// map, a channel or a function it only identifies the value.
func (v *RValue) UnsafePointer() Loose {
	v.mustValid("UnsafePointer")
	host := func(p unsafe.Pointer) runtime.Value {
		if p == nil {
			return nil
		}
		return &runtime.GoValue{V: p}
	}
	var x runtime.Value
	if v.host() {
		x = host(v.rv.UnsafePointer())
	} else {
		x = runtime.Unwrap(v.get())
		switch v.Kind() {
		case reflect.String:
			if s, ok := x.(string); ok && s == "" {
				x = nil
			} else if ok {
				x = &runtime.GoValue{V: &runtime.StringPtr{S: s}}
			}
		case reflect.Slice:
			if v.IsNil() {
				x = nil
			} else if s, ok := x.(*runtime.Slice); ok {
				if _, ok := runtime.AddrOf(s); ok && s.Len() == 0 {
					s = s.Reslice(0, 1, 0, s.Typ, false) // the element in its capacity
				} else if !ok && s.Len() == 0 {
					x = host(unsafe.Pointer(&unknownAddr))
					break
				}
				x = &runtime.IndexRef{Base: s, Key: int64(0)}
			}
		case reflect.Chan, reflect.Func, reflect.Map:
			if v.IsNil() {
				x = nil
			} else if v.symbol != "" {
				x = host(runtime.WrapperAddr(v.method, v.symbol))
			} else if p, ok := runtime.AddrOf(x); ok {
				x = host(p)
			} else {
				x = host(unsafe.Pointer(&unknownAddr))
			}
		case reflect.Ptr, reflect.UnsafePointer:
			if v.IsNil() {
				x = nil
			}
		default:
			trap("call of reflect.Value.UnsafePointer on %s Value", v.kindStr())
		}
	}
	if v.e == nil || v.e.h.UnsafePointer == nil {
		return x
	}
	td := v.e.h.UnsafePointer()
	switch {
	case td == nil:
		return x
	case x == nil:
		return &runtime.TypedNil{Typ: td}
	}
	return runtime.Tag(td, x)
}

// unknownAddr is what [RValue.UnsafePointer] points at for a value without an
// address of its own.
var unknownAddr byte

// UnsafeAddr reports, for a script value, the address of its location as
// [runtime.AddrOf] sees it. reflect.NewAt accepts the address back for as
// long as the location is alive.
func (v *RValue) UnsafeAddr() uintptr {
	v.mustValid("UnsafeAddr")
	if v.host() {
		addr := v.rv.UnsafeAddr()
		v.e.hostAddrs.add(addr, v.rv)
		return addr
	}
	if v.ref == nil {
		plain("reflect.Value.UnsafeAddr of unaddressable value")
	}
	if pt, ok := v.vc.(pointerTable); ok {
		if addr, ok := pt.PointerAddr(v.ref); ok {
			return uintptr(addr)
		}
	}
	return addrOf(v.ref)
}

// CanComplex / Overflow* follow.

func (v *RValue) OverflowInt(x int64) bool {
	v.mustValid("OverflowInt")
	if v.host() {
		return v.rv.OverflowInt(x)
	}
	switch v.Kind() {
	case reflect.Int:
		return x != int64(int(x))
	case reflect.Int64:
		return false
	case reflect.Int8:
		return x < -128 || x > 127
	case reflect.Int16:
		return x < -32768 || x > 32767
	case reflect.Int32:
		return x < -2147483648 || x > 2147483647
	}
	plain("reflect: call of reflect.Value.OverflowInt on %s Value", v.kindStr())
	return false
}

func (v *RValue) OverflowUint(x uint64) bool {
	v.mustValid("OverflowUint")
	if v.host() {
		return v.rv.OverflowUint(x)
	}
	switch v.Kind() {
	case reflect.Uint, reflect.Uint64, reflect.Uintptr:
		return x != uint64(uint(x))
	case reflect.Uint8:
		return x > 255
	case reflect.Uint16:
		return x > 65535
	case reflect.Uint32:
		return x > 4294967295
	}
	plain("reflect: call of reflect.Value.OverflowUint on %s Value", v.kindStr())
	return false
}

func (v *RValue) OverflowFloat(x float64) bool {
	v.mustValid("OverflowFloat")
	if v.host() {
		return v.rv.OverflowFloat(x)
	}
	switch v.Kind() {
	case reflect.Float32:
		return reflect.ValueOf(float32(0)).OverflowFloat(x)
	case reflect.Float64:
		return false
	}
	plain("reflect: call of reflect.Value.OverflowFloat on %s Value", v.kindStr())
	return false
}

func (v *RValue) OverflowComplex(x complex128) bool {
	v.mustValid("OverflowComplex")
	if v.host() {
		return v.rv.OverflowComplex(x)
	}
	switch v.Kind() {
	case reflect.Complex64:
		return reflect.ValueOf(complex64(0)).OverflowComplex(x)
	case reflect.Complex128:
		return false
	}
	plain("reflect: call of reflect.Value.OverflowComplex on %s Value", v.kindStr())
	return false
}

// ---- channel ops ----

func (v *RValue) Recv() (*RValue, bool) {
	v.mustValid("Recv")
	if v.Kind() == reflect.Chan {
		v.mustBeExported("Recv")
	}
	if v.host() {
		x, ok := v.rv.Recv()
		return v.e.wrapHost(v.vc, x), ok
	}
	if c, ok := runtime.Unwrap(v.get()).(*runtime.Chan); ok {
		x, ok := <-c.C
		return v.received(x, ok), ok
	}
	trap("call of reflect.Value.Recv on %s Value", v.kindStr())
	return nil, false
}

// received is the value that a receive on the script channel v answers:
// the zero of the element type once the channel is closed.
func (v *RValue) received(x runtime.Value, ok bool) *RValue {
	et := v.e.elemOf(v.td)
	if ok || et == nil {
		return v.e.wrap(v.vc, runtime.Copy(x), nil, et)
	}
	return &RValue{e: v.e, vc: v.vc, val: v.e.zeroOf(v.vc, et), td: et}
}

func (v *RValue) Send(x *RValue) {
	v.mustValid("Send")
	if v.Kind() == reflect.Chan {
		v.mustBeExported("Send")
		x.mustBeExported("Send")
	}
	if v.host() {
		// Go checks the chan kind before touching the element — a
		// non-chan receiver dies on 'call of reflect.Value.Send on
		// X Value' even when the arg would not marshal. Let rv.Send
		// deliver that panic itself.
		if v.rv.Kind() != reflect.Chan {
			v.rv.Send(v.rv)
		}
		xr, err := toHost(x.ifaceVal(), v.rv.Type().Elem(), v.e)
		if err != nil {
			trap("reflect.Value.Send: %s", err)
		}
		v.rv.Send(xr)
		return
	}
	if c, ok := runtime.Unwrap(v.get()).(*runtime.Chan); ok {
		c.C <- x.slotVal(v.e.elemRType(v.td))
		return
	}
	trap("call of reflect.Value.Send on %s Value", v.kindStr())
}

func (v *RValue) TryRecv() (*RValue, bool) {
	v.mustValid("TryRecv")
	if v.Kind() == reflect.Chan {
		v.mustBeExported("TryRecv")
	}
	if v.host() {
		x, ok := v.rv.TryRecv()
		return v.e.wrapHost(v.vc, x), ok
	}
	if c, ok := runtime.Unwrap(v.get()).(*runtime.Chan); ok {
		select {
		case x, ok := <-c.C:
			return v.received(x, ok), ok
		default:
			return &RValue{e: v.e, vc: v.vc}, false
		}
	}
	trap("call of reflect.Value.TryRecv on %s Value", v.kindStr())
	return nil, false
}

func (v *RValue) TrySend(x *RValue) bool {
	v.mustValid("TrySend")
	if v.Kind() == reflect.Chan {
		v.mustBeExported("TrySend")
		x.mustBeExported("TrySend")
	}
	if v.host() {
		// same order as Send: the receiver kind check precedes any
		// work on the argument.
		if v.rv.Kind() != reflect.Chan {
			v.rv.TrySend(v.rv)
		}
		xr, err := toHost(x.ifaceVal(), v.rv.Type().Elem(), v.e)
		if err != nil {
			trap("reflect.Value.TrySend: %s", err)
		}
		return v.rv.TrySend(xr)
	}
	if c, ok := runtime.Unwrap(v.get()).(*runtime.Chan); ok {
		select {
		case c.C <- x.slotVal(v.e.elemRType(v.td)):
			return true
		default:
			return false
		}
	}
	trap("call of reflect.Value.TrySend on %s Value", v.kindStr())
	return false
}

func (v *RValue) Close() {
	v.mustValid("Close")
	if v.Kind() == reflect.Chan {
		v.mustBeExported("Close")
	}
	if v.host() {
		v.rv.Close()
		return
	}
	if c, ok := runtime.Unwrap(v.get()).(*runtime.Chan); ok {
		close(c.C)
		return
	}
	trap("call of reflect.Value.Close on %s Value", v.kindStr())
}

// ---- helpers ----

func isExported(name string) bool {
	if name == "" {
		return false
	}
	return unicode.IsUpper(rune(name[0]))
}

// arrayTypeOf returns td's underlying fixed-size ArrayType — nil for
// slice typedefs (their AST has no length).
func arrayTypeOf(td *runtime.TypeDef) *ast.ArrayType {
	at := runtime.ArrayASTOf(td)
	if at == nil || at.Len == nil {
		return nil
	}
	return at
}

// slotVal returns v's value as a variable of type t holds it: a nil pointer,
// slice, map, chan or func is nil there, but not when t, or a nil t of
// unknown type, is an interface.
func (v *RValue) slotVal(t *RType) runtime.Value {
	x := normVal(v.ifaceVal())
	if td := runtime.BoxedNilTyp(x); td != nil && t != nil && t.Kind() != reflect.Interface {
		return &runtime.TypedNil{Typ: td}
	}
	return v.typedAs(t, x)
}

// elemRType returns the type of td's elements, or nil.
func (e *Env) elemRType(td *runtime.TypeDef) *RType {
	if et := e.elemOf(td); et != nil {
		return e.rtypeOf(et)
	}
	return nil
}

// normVal normalizes an ifaceVal payload back into a script value:
// runtime values pass through; bare host objects get their GoValue box.
func normVal(v any) runtime.Value {
	switch v.(type) {
	case nil:
		return runtime.NIL
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil,
		*runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef,
		*runtime.Slice, *runtime.Map, *runtime.Struct, *runtime.Chan,
		*runtime.Function, *runtime.Closure, *runtime.BoundMethod,
		*runtime.BuiltinFunc, *runtime.Named, *runtime.UConst,
		*runtime.Tuple, *runtime.GoValue, *runtime.TypeDef, *runtime.Package,
		int64, float64, string, bool:
		return v
	}
	return &runtime.GoValue{V: v}
}

// strToBytes builds a script []byte from a string — the shared shape
// every string->[]byte projection produces (runtime.BytesOf).
func strToBytes(s string) *runtime.Slice {
	return runtime.BytesOf(s)
}

// strToRunes builds a script []rune from a string, decoding UTF-8 like
// Go's []rune(s) conversion (each undecodable byte becomes RuneError).
func strToRunes(s string) *runtime.Slice {
	rs := []rune(s)
	elems := make([]runtime.Value, len(rs))
	for i, r := range rs {
		elems[i] = int64(r)
	}
	return runtime.NewSlice(elems, &runtime.TypeDef{
		Kind: runtime.KindSlice, Elem: &runtime.TypeDef{Name: "rune"}})
}

// hostArg returns the pointer host code takes for v, a script pointer to a
// variable of a host struct type: the one to the struct the variable holds,
// so that both sides see each other's writes. Other values stay as they are.
func hostArg(v runtime.Value) runtime.Value {
	switch v.(type) {
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
	default:
		return v
	}
	x, ok := runtime.Deref(v)
	if !ok || !runtime.HostStructTagged(x) {
		return v
	}
	gv, ok := runtime.Unwrap(x).(*runtime.GoValue)
	if !ok {
		return v
	}
	if rv := reflect.ValueOf(gv.V); rv.Kind() == reflect.Struct {
		// the variable holds the struct itself, as a zero one does: give it
		// one that has an address
		p := reflect.New(rv.Type())
		p.Elem().Set(rv)
		gv = &runtime.GoValue{V: p.Interface()}
		if !runtime.SetRef(v, runtime.Tag(runtime.TagOf(x), gv)) {
			return v
		}
		// SetRef stores a copy
		if x, ok = runtime.Deref(v); !ok {
			return v
		}
		if gv, ok = runtime.Unwrap(x).(*runtime.GoValue); !ok {
			return v
		}
	}
	if reflect.ValueOf(gv.V).Kind() != reflect.Pointer {
		return v
	}
	return gv
}

// toHost marshals a script-side value into a host reflect.Value for
// the target type — the narrow bridge used when a host-domain value
// absorbs a script one.
func toHost(v any, t reflect.Type, e *Env) (reflect.Value, error) {
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface && t.NumMethod() > 0 {
		v = hostArg(v)
	}
	switch x := v.(type) {
	case nil, runtime.Nil:
		return reflect.Zero(t), nil
	case *RValue:
		if t == reflect.TypeFor[RValue]() {
			return reflect.ValueOf(x).Elem(), nil // into the box of a reflect.Value
		}
	case *runtime.IfaceNil:
		if td := runtime.BoxedNilTyp(x); td != nil && t.Kind() != reflect.Interface {
			return toHost(&runtime.TypedNil{Typ: td}, t, e)
		}
	case *runtime.TypedNil:
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
			return reflect.Zero(t), nil
		}
	case *runtime.Slice:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			if b, ok := x.Bytes(); ok {
				return reflect.ValueOf(b).Convert(t), nil
			}
		}
	case *runtime.GoValue:
		rv := reflect.ValueOf(x.V)
		if rv.IsValid() && rv.Type().AssignableTo(t) {
			return rv, nil
		}
		if rv.IsValid() && rv.Type().ConvertibleTo(t) {
			return rv.Convert(t), nil
		}
		if e != nil && e.h.UnwrapHost != nil {
			if rv, ok := e.h.UnwrapHost(x.V, t); ok {
				return rv, nil
			}
		}
		return reflect.Value{}, fmt.Errorf("cannot use %T as %s", x.V, t)
	case int64:
		switch {
		case t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64:
			rv := reflect.New(t).Elem()
			rv.SetInt(x)
			return rv, nil
		case t.Kind() >= reflect.Uint && t.Kind() <= reflect.Uintptr:
			rv := reflect.New(t).Elem()
			rv.SetUint(uint64(x))
			return rv, nil
		case t.Kind() >= reflect.Float32 && t.Kind() <= reflect.Float64:
			rv := reflect.New(t).Elem()
			rv.SetFloat(float64(x))
			return rv, nil
		case t.Kind() == reflect.Interface:
			return reflect.ValueOf(x), nil
		}
	case float64:
		if t.Kind() >= reflect.Float32 && t.Kind() <= reflect.Float64 {
			rv := reflect.New(t).Elem()
			rv.SetFloat(x)
			return rv, nil
		}
	case string:
		if t.Kind() == reflect.String {
			rv := reflect.New(t).Elem()
			rv.SetString(x)
			return rv, nil
		}
	case bool:
		if t.Kind() == reflect.Bool {
			rv := reflect.New(t).Elem()
			rv.SetBool(x)
			return rv, nil
		}
	case *runtime.Named:
		// a named func value crossing an `any` slot keeps its tag —
		// containers storing `any` (sync.Map, sort.Interface-ish paths)
		// must hand back the same interface value: `Decompressor(f)`
		// stored and loaded still asserts to zip.Decompressor, not to
		// the unnamed signature's func type.
		if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
			switch x.V.(type) {
			case *runtime.Function, *runtime.Closure,
				*runtime.BoundMethod, *runtime.BuiltinFunc:
				return reflect.ValueOf(x), nil
			}
		}
		return toHost(x.V, t, e)
	}
	if rv := reflect.ValueOf(v); rv.IsValid() && rv.Type().AssignableTo(t) {
		return rv, nil
	}
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		rv := reflect.New(t).Elem()
		rv.Set(reflect.ValueOf(v))
		return rv, nil
	}
	// A proxy box stands in for its public type — a reflect call site
	// demanding *time.Timer unwraps the box to the real timer.
	if e != nil && e.h.UnwrapHost != nil {
		if rv, ok := e.h.UnwrapHost(v, t); ok {
			return rv, nil
		}
	}
	return reflect.Value{}, fmt.Errorf("cannot marshal %T to %s", v, t)
}

// valueEqual is a small structural equality for Equal().
func valueEqual(a, b any, depth int) bool {
	if depth > 32 {
		return true // cycle break
	}
	if a == nil && b == nil {
		return true
	}
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case *runtime.Named:
		if y, ok := b.(*runtime.Named); ok {
			return valueEqual(x.V, y.V, depth+1)
		}
		return valueEqual(x.V, b, depth+1)
	case *runtime.Struct:
		if y, ok := b.(*runtime.Struct); ok {
			if len(x.Fields) != len(y.Fields) {
				return false
			}
			for i := range x.Fields {
				if !valueEqual(x.Fields[i], y.Fields[i], depth+1) {
					return false
				}
			}
			return true
		}
		return false
	case *runtime.Slice:
		if y, ok := b.(*runtime.Slice); ok {
			if x.Len() != y.Len() {
				return false
			}
			for i := int64(0); i < x.Len(); i++ {
				if !valueEqual(x.Elem(i), y.Elem(i), depth+1) {
					return false
				}
			}
			return true
		}
		return false
	case *runtime.Map:
		if y, ok := b.(*runtime.Map); ok {
			if x.Len() != y.Len() {
				return false
			}
			display, _ := x.SnapshotKeys()
			for _, k := range display {
				xv, _ := x.Get(k)
				yv, ok := y.Get(k)
				if !ok || !valueEqual(xv, yv, depth+1) {
					return false
				}
			}
			return true
		}
		return false
	case *runtime.GoValue:
		if y, ok := b.(*runtime.GoValue); ok {
			return reflect.DeepEqual(x.V, y.V)
		}
		return false
	}
	return a == b
}
