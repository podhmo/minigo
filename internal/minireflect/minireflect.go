// Package minireflect implements the standard "reflect" package for minigo
// scripts, natively over script values.
//
// [Symbols] returns the members to bind under the "reflect" import path,
// given the engine's type machinery as [Hooks]. [SizeOf], [AlignOf] and
// [OffsetOf] expose the same declared-type layout for unsafe.Sizeof,
// unsafe.Alignof and unsafe.Offsetof.
//
// Scripts see reflect.Value as [RValue] and reflect.Type as [RType]. Host
// code receives them boxed in a [runtime.GoValue]; [RValue.Payload] gives
// what fmt should print for a Value. An RValue belongs to one of two
// domains:
//
//   - script domain: it views a [runtime.Value] together with its settable
//     location, so Set writes through to the script variable, field or
//     element.
//   - host domain: a value obtained from a [runtime.GoValue] delegates to a
//     real reflect.Value, so host objects keep their methods and
//     unexported state.
//
// Types are interned: two RTypes for the same type are the same pointer,
// so `v.Type() == t` works across both domains.
//
// A few reflect functions, such as StructOf, are bound but
// report an error when called.
package minireflect

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// Hooks carries the engine's type resolution into this package.
//
// Any hook may be nil. A nil hook, or one that returns an error, counts as
// no answer: the query that needed it degrades (kind Invalid, no element
// type, no fields or methods) instead of failing. The exception is
// ResolveType: [RType.In] and [RType.Out] on a script func type panic when
// it is nil or fails.
type Hooks struct {
	// ElemOf resolves the element type of a pointer, slice, map, or
	// chan typedef.
	ElemOf func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// ResolveType resolves a type expression in a declaring type's
	// context (used for map keys and anon element types).
	ResolveType func(from *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, error)
	// FieldTypes returns the declared field types of a struct typedef,
	// one per field in declaration order.
	FieldTypes func(td *runtime.TypeDef) ([]*runtime.TypeDef, error)
	// TypeMethods returns the method names of a typedef's method set.
	// This package does not consult it.
	TypeMethods func(td *runtime.TypeDef) (map[string]bool, error)
	// IfaceReqs returns the required methods of an interface typedef;
	// RType.Implements uses it when comparing method signatures.
	IfaceReqs func(td *runtime.TypeDef) (map[string]bool, error)
	// Underlying resolves a typedef's underlying type.
	Underlying func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// AliasOf resolves a KindAlias typedef one hop to its target
	// (`type A = B` gives B). Nil treats an alias as a type of its own
	// name.
	AliasOf func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// MethodSet returns the typedef's method set as functions: declared
	// plus promoted, following Go's receiver rule, unexported members
	// included. For an interface typedef it returns each required
	// method with its signature.
	MethodSet func(td *runtime.TypeDef) (map[string]*runtime.Function, error)
	// TypeAlias maps an internal host type to the public type it
	// stands in for (for example a proxy for *time.Ticker), so reflect
	// reports the public type. Nil keeps every host type as-is.
	TypeAlias func(rt reflect.Type) reflect.Type
	// UnwrapHost converts a value to a host reflect.Value of type t
	// where a call needs that exact type: the inverse of TypeAlias,
	// turning a proxy back into the real value. It is consulted only
	// after the ordinary conversions fail; returning false (or a nil
	// hook) leaves that failure in place.
	UnwrapHost func(v any, t reflect.Type) (reflect.Value, bool)
	// HostTwin returns the typedef scripts see for a named host type,
	// nil when no package declares one.
	HostTwin func(rt reflect.Type) *runtime.TypeDef
	// UnsafePointer returns the typedef of unsafe.Pointer. Without it,
	// pointers this package makes are of no particular type.
	UnsafePointer func() *runtime.TypeDef
	// ConstEval evaluates a constant expression at package scope, for the
	// length of an array type. Nil leaves only lengths evaluated before.
	ConstEval func(pkg *runtime.Package, file *syntax.File, x ast.Expr) (constant.Value, bool)
}

// Env is the state shared by the members one [Symbols] call returns:
// the [Hooks] and the table that interns [RType] values.
//
// Named types intern by package-qualified name, for script and host types
// alike, which is what makes RTypes compare equal across domains;
// anonymous types intern by structure. Entries are never evicted, so a
// type redeclared under the same name keeps its first RType.
type Env struct {
	h Hooks
	// valueTD is the reflect.Value typedef — bound function results
	// boxing a *RValue tag it so `v := reflect.ValueOf(x)` carries the
	// declared type the way a source-level `reflect.Value` return would.
	valueTD   *runtime.TypeDef
	types     sync.Map                          // canonical key -> *RType
	vc        atomic.Value                      // runtime.VMCaller — the engine that bound this Env
	facadeTyp map[reflect.Type]*runtime.TypeDef // facade host type -> public typedef
	facadePub map[reflect.Type]reflect.Type     // internal facade type -> real gc type
	facadeRT  map[*runtime.TypeDef]reflect.Type // public typedef -> real gc type
	hostAddrs hostAddrs                         // recent UnsafeAddr results of host values
}

// note records the engine's caller context on every builtin entry, for
// values built on secondary paths (Type.Method Func, host method thunks)
// that hold no caller of their own. Concurrent Calls overwrite each
// other's, so it may belong to another, even an ended, process: use it to
// look up members, and run script code only through [ForCall].
func (e *Env) note(vc runtime.VMCaller) {
	if vc != nil {
		e.vc.Store(vc)
	}
}

// caller returns the recorded engine caller, nil before any builtin ran.
func (e *Env) caller() runtime.VMCaller {
	if x := e.vc.Load(); x != nil {
		return x.(runtime.VMCaller)
	}
	return nil
}

// Symbols returns the members of the "reflect" package for one engine,
// keyed by name, to bind under the "reflect" import path. DeepEqual is not
// included; the caller adds its own.
func Symbols(h Hooks) map[string]runtime.Value {
	_, syms := New(h)
	return syms
}

// New is [Symbols] that also returns the Env the symbols share, for
// callers that hand out type descriptors of their own ([Env.TypeValue]).
func New(h Hooks) (*Env, map[string]runtime.Value) {
	// Interpreting reflect's own source is not an option: reflect.TypeOf
	// bottoms out in internal/abi and unsafe.Pointer reinterpretation,
	// which the host-object value model cannot execute.
	e := &Env{h: h}
	valueTD := &runtime.TypeDef{
		Name:    "reflect.Value",
		Kind:    runtime.KindStruct,
		HostNew: func() any { return &RValue{} },
	}
	e.valueTD = valueTD
	syms := map[string]runtime.Value{
		"ValueOf":         e.fn("reflect.ValueOf", e.valueOf),
		"TypeOf":          e.fn("reflect.TypeOf", e.typeOf),
		"Indirect":        e.fn("reflect.Indirect", e.indirect),
		"New":             e.fn("reflect.New", e.new_),
		"NewAt":           e.fn("reflect.NewAt", e.newAt),
		"Zero":            e.fn("reflect.Zero", e.zero),
		"PtrTo":           e.fn("reflect.PtrTo", e.ptrTo),
		"PointerTo":       e.fn("reflect.PointerTo", e.ptrTo),
		"SliceOf":         e.fn("reflect.SliceOf", e.sliceOf),
		"MapOf":           e.fn("reflect.MapOf", e.mapOf),
		"ChanOf":          e.fn("reflect.ChanOf", e.chanOf),
		"ArrayOf":         e.fn("reflect.ArrayOf", e.arrayOf),
		"FuncOf":          e.fn("reflect.FuncOf", e.funcOf),
		"StructOf":        e.fn("reflect.StructOf", e.unsupported("reflect.StructOf")),
		"MakeSlice":       e.fn("reflect.MakeSlice", e.makeSlice),
		"MakeMap":         e.fn("reflect.MakeMap", e.makeMap),
		"MakeMapWithSize": e.fn("reflect.MakeMapWithSize", e.makeMapWithSize),
		"MakeFunc":        e.fn("reflect.MakeFunc", e.makeFunc),
		"MakeChan":        e.fn("reflect.MakeChan", e.makeChan),
		"Append":          e.fn("reflect.Append", e.append_),
		"AppendSlice":     e.fn("reflect.AppendSlice", e.appendSlice),
		"Copy":            e.fn("reflect.Copy", e.copy_),
		"Select":          e.fn("reflect.Select", e.select_),
		"Swapper":         e.fn("reflect.Swapper", e.swapper),
		"VisibleFields":   e.fn("reflect.VisibleFields", e.visibleFields),
		"TypeAssert":      e.typeAssert(),
		"TypeFor":         e.typeFor(),
		// The two public shell types. `var v reflect.Value` produces a
		// host-boxed zero facade value; `var t reflect.Type` is an
		// interface typedef so `t == nil` and method checks behave.
		"Value": valueTD,
		"Type": &runtime.TypeDef{
			Name: "reflect.Type",
			Kind: runtime.KindInterface,
			MReqs: []string{
				"Align", "AssignableTo", "Bits", "Comparable",
				"ConvertibleTo", "Elem", "Field", "FieldAlign",
				"FieldByIndex", "FieldByName", "Implements", "In",
				"IsVariadic", "Key", "Kind", "Len", "Method",
				"MethodByName", "Name", "NumField", "NumIn",
				"NumMethod", "NumOut", "Out", "PkgPath", "String",
			},
		},
		// StructTag and StructField delegate to real host types. Its
		// payload stays a script string (Go's StructTag ops are string
		// ops); member access materializes the host type for Get/Lookup.
		"StructTag": &runtime.TypeDef{
			Name:    "reflect.StructTag",
			Kind:    runtime.KindNamedBasic,
			HostNew: func() any { return reflect.StructTag("") },
		},
		// Kind and ChanDir name the real host enums, so a script
		// signature like `func f(k reflect.Kind)` binds Kind() results.
		"Kind": &runtime.TypeDef{
			Name:    "reflect.Kind",
			Kind:    runtime.KindNamedBasic,
			HostNew: func() any { return reflect.Invalid },
		},
		"ChanDir": &runtime.TypeDef{
			Name:    "reflect.ChanDir",
			Kind:    runtime.KindNamedBasic,
			HostNew: func() any { return reflect.ChanDir(0) },
		},
		"StructField": &runtime.TypeDef{
			Name:    "reflect.StructField",
			Kind:    runtime.KindStruct,
			HostNew: func() any { return &StructField{} },
		},
		"Method": &runtime.TypeDef{
			Name:    "reflect.Method",
			Kind:    runtime.KindStruct,
			HostNew: func() any { return &Method{} },
		},
		"MapIter": &runtime.TypeDef{
			Name:    "reflect.MapIter",
			Kind:    runtime.KindStruct,
			HostNew: func() any { return &MapIter{} },
		},
		"StringHeader": &runtime.TypeDef{
			Name:    "reflect.StringHeader",
			Kind:    runtime.KindStruct,
			HostNew: func() any { return reflect.New(stringHeaderType).Interface() },
		},
		"SliceHeader": &runtime.TypeDef{
			Name:    "reflect.SliceHeader",
			Kind:    runtime.KindStruct,
			HostNew: func() any { return reflect.New(sliceHeaderType).Interface() },
		},
	}
	selectSyms(syms)
	// Host types that stand in for the facade's public types map back
	// to their typedefs, so a signature or field spelled with one
	// (`func() reflect.Value`, `reflect.Kind`) reports the public type
	// rather than the internal implementation's.
	e.facadeTyp = map[reflect.Type]*runtime.TypeDef{}
	for _, s := range syms {
		if td, ok := s.(*runtime.TypeDef); ok && td.HostNew != nil {
			e.facadeTyp[reflect.TypeOf(td.HostNew())] = td
		}
	}
	// ...and the real gc types the internals stand in for, so a host
	// signature already spelled with them resolves to the same typedef.
	for pub, name := range map[reflect.Type]string{
		reflect.TypeOf(reflect.Value{}):       "Value",
		reflect.TypeOf(reflect.MapIter{}):     "MapIter",
		reflect.TypeOf(reflect.StructField{}): "StructField",
		reflect.TypeOf(reflect.Method{}):      "Method",
	} {
		if td, ok := syms[name].(*runtime.TypeDef); ok {
			e.facadeTyp[pub] = td
			e.facadeTyp[reflect.PointerTo(pub)] =
				&runtime.TypeDef{Kind: runtime.KindPointer, Elem: td}
		}
	}
	if td, ok := syms["Type"].(*runtime.TypeDef); ok {
		e.facadeTyp[reflect.TypeOf(&RType{})] = td
		e.facadeTyp[reflect.TypeOf((*reflect.Type)(nil)).Elem()] = td
	}
	// The public typedefs' real gc counterparts: rtypeOf attaches one
	// to the facade's RType so field/kind/spelling ops see the real
	// type (reflect.Value's abi fields, MapIter's methods), while
	// methodRT maps it back to the internal type — its methods are
	// the ones callable on facade receivers.
	e.facadeRT = map[*runtime.TypeDef]reflect.Type{}
	for name, pub := range map[string]reflect.Type{
		"Value":       reflect.TypeOf(reflect.Value{}),
		"Type":        reflect.TypeOf((*reflect.Type)(nil)).Elem(),
		"MapIter":     reflect.TypeOf(reflect.MapIter{}),
		"StructField": reflect.TypeOf(reflect.StructField{}),
		"Method":      reflect.TypeOf(reflect.Method{}),
		"StructTag":   reflect.TypeOf(reflect.StructTag("")),
		"Kind":        reflect.TypeOf(reflect.Invalid),
		"ChanDir":     reflect.TypeOf(reflect.ChanDir(0)),
	} {
		if td, ok := syms[name].(*runtime.TypeDef); ok {
			e.facadeRT[td] = pub
		}
	}
	// Value-type method sets come from the real gc types themselves —
	// enumeration matches gc exactly (the facade cannot call through
	// Method.Func anyway; a facade receiver never marshals to a real
	// reflect.Value).
	// The internal types' real gc counterparts — publicRT rewrites
	// host signatures with them so `Method.Type` spells
	// `func(*reflect.MapIter) reflect.Value`.
	e.facadePub = map[reflect.Type]reflect.Type{
		reflect.TypeOf(&RValue{}):      reflect.TypeOf(reflect.Value{}),
		reflect.TypeOf(&RType{}):       reflect.TypeOf((*reflect.Type)(nil)).Elem(),
		reflect.TypeOf(&MapIter{}):     reflect.TypeOf(&reflect.MapIter{}),
		reflect.TypeOf(&StructField{}): reflect.TypeOf(&reflect.StructField{}),
	}
	// Kind constants are the real reflect.Kind values: they format as
	// "int"/"struct" and compare equal to RValue.Kind() results.
	for _, k := range []struct {
		name string
		kind reflect.Kind
	}{
		{"Invalid", reflect.Invalid},
		{"Bool", reflect.Bool},
		{"Int", reflect.Int}, {"Int8", reflect.Int8}, {"Int16", reflect.Int16},
		{"Int32", reflect.Int32}, {"Int64", reflect.Int64},
		{"Uint", reflect.Uint}, {"Uint8", reflect.Uint8}, {"Uint16", reflect.Uint16},
		{"Uint32", reflect.Uint32}, {"Uint64", reflect.Uint64},
		{"Uintptr", reflect.Uintptr},
		{"Float32", reflect.Float32}, {"Float64", reflect.Float64},
		{"Complex64", reflect.Complex64}, {"Complex128", reflect.Complex128},
		{"Array", reflect.Array}, {"Chan", reflect.Chan}, {"Func", reflect.Func},
		{"Interface", reflect.Interface}, {"Map", reflect.Map},
		{"Ptr", reflect.Ptr}, {"Pointer", reflect.Pointer},
		{"Slice", reflect.Slice}, {"String", reflect.String},
		{"Struct", reflect.Struct}, {"UnsafePointer", reflect.UnsafePointer},
	} {
		syms[k.name] = &runtime.GoValue{V: k.kind}
	}
	for _, d := range []struct {
		name string
		dir  reflect.ChanDir
	}{
		{"RecvDir", reflect.RecvDir}, {"SendDir", reflect.SendDir}, {"BothDir", reflect.BothDir},
	} {
		syms[d.name] = &runtime.GoValue{V: d.dir}
	}
	return e, syms
}

// TypeValue returns td as the reflect.Type value scripts see, equal to
// what the Env's own TypeOf and TypeFor answer for the type.
func (e *Env) TypeValue(td *runtime.TypeDef) runtime.Value {
	return &runtime.GoValue{V: e.rtypeOf(td)}
}

// fn wraps a facade function as a BuiltinFunc.
func (e *Env) fn(name string, f func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error)) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		e.note(vc)
		return f(vc, args)
	}}
}

// typeFor is the generic builtin behind reflect.TypeFor[T]: the type
// argument arrives through instantiation, not the call's value args.
func (e *Env) typeFor() *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{
		Name: "reflect.TypeFor",
		Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return nil, fmt.Errorf("reflect.TypeFor requires a type argument")
		},
		GenFn: func(vc runtime.VMCaller, targs []runtime.Value, args []runtime.Value) (runtime.Value, error) {
			e.note(vc)
			if len(targs) != 1 {
				return nil, fmt.Errorf("reflect.TypeFor takes 1 type argument, got %d", len(targs))
			}
			if len(args) != 0 {
				return nil, fmt.Errorf("reflect.TypeFor takes no value arguments")
			}
			td, ok := targs[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("reflect.TypeFor: type argument is %T, not a type", targs[0])
			}
			return &runtime.GoValue{V: e.rtypeOf(td)}, nil
		},
	}
}

// typeAssert is the generic builtin behind reflect.TypeAssert[T]: the
// comma-ok type assertion over a facade Value, matching Go 1.25's
// semantics — panic on a zero or read-only Value, otherwise return the
// payload typed as T with ok, or T's zero with !ok. Concrete T requires
// the payload's exact type; interface T requires the dynamic type to
// implement it; an interface-typed v asserts its dynamic payload (a nil
// interface asserts to nothing).
func (e *Env) typeAssert() *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{
		Name: "reflect.TypeAssert",
		Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return nil, fmt.Errorf("reflect.TypeAssert requires a type argument")
		},
		GenFn: func(vc runtime.VMCaller, targs []runtime.Value, args []runtime.Value) (runtime.Value, error) {
			e.note(vc)
			if len(targs) != 1 {
				return nil, fmt.Errorf("reflect.TypeAssert takes 1 type argument, got %d", len(targs))
			}
			if len(args) != 1 {
				return nil, fmt.Errorf("reflect.TypeAssert takes 1 value argument, got %d", len(args))
			}
			td, ok := targs[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("reflect.TypeAssert: type argument is %T, not a type", targs[0])
			}
			v := asRValue(args[0])
			if v == nil {
				return nil, fmt.Errorf("reflect.TypeAssert: arg is %T, not a reflect.Value", args[0])
			}
			if !v.IsValid() {
				trap("call of reflect.TypeAssert on zero Value")
			}
			// Go gates on flagRO — for a host value that flag lives
			// inside v.rv (CanInterface), not in our ro field, so a
			// chain like Field(unexported).Indirect still counts.
			if v.ro || (v.host() && !v.rv.CanInterface()) {
				plain("reflect.TypeAssert: cannot return value obtained from unexported field or method")
			}
			tR := e.rtypeOf(td)
			// the type checked against T: the payload's dynamic type.
			// An interface-typed v carries its concrete payload like Go's
			// v.Interface(), so Type() is enough for concrete v while an
			// interface-kind v needs the payload inside it.
			var vt *RType
			switch {
			case v.host():
				if v.rv.Kind() == reflect.Interface {
					if x := v.rv.Interface(); x != nil {
						vt = e.hostTypeOf(reflect.TypeOf(x))
					}
				} else {
					vt = v.Type()
				}
			case v.Kind() == reflect.Interface:
				x := v.get()
				if in, isIN := x.(*runtime.IfaceNil); isIN && runtime.IsNilIface(in) {
					// a nil interface has no dynamic type — the
					// assert fails regardless of the static tag
					// (typeOfValue now reports the tag itself).
					break
				}
				if dt := typeOfValue(e, x); dt != nil {
					vt = e.rtypeOf(dt)
				}
			default:
				vt = v.Type()
			}
			ok = false
			if vt != nil {
				if td.Kind == runtime.KindInterface {
					ok = vt.Implements(tR)
				} else {
					ok = vt == tR
				}
			}
			if !ok {
				return &runtime.Tuple{Elems: []runtime.Value{e.zeroOf(vc, td), false}}, nil
			}
			// a successful concrete x.(T) pulls the bare payload out
			// of the interface box — a typed nil boxed in one must
			// come back as a TypedNil, not the raw IfaceNil (same
			// rule vm's unboxAsserted applies), so `p == nil` and
			// binding to *T both behave. Interface-typed targets
			// keep the box (re-tagged on the iface-slot boundary).
			out := normVal(v.ifaceVal())
			switch {
			case td.Kind == runtime.KindInterface:
				// x.(I) keeps the interface box — a typed nil
				// asserted to an interface type stays a boxed nil
				// (IfaceNil{*T}), not a bare TypedNil: `p == nil`
				// must read false like a direct `var s I = (*T)(nil)`.
				if tn, isTN := out.(*runtime.TypedNil); isTN {
					out = &runtime.IfaceNil{Typ: tn.Typ}
				}
			default:
				if bt := runtime.BoxedNilTyp(out); bt != nil {
					out = &runtime.TypedNil{Typ: bt}
				}
			}
			return &runtime.Tuple{Elems: []runtime.Value{out, true}}, nil
		},
	}
}

// unsupported returns a builtin that traps loudly instead of silently
// doing the wrong thing — the "reject with a trap" rule for reflect
// surface the facade does not implement.
func (e *Env) unsupported(name string) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return nil, fmt.Errorf("%s is not supported by minigo's reflect facade", name)
	}
}

// trap mirrors reflect's panic-on-misuse convention. Panicking a
// *runtime.Panic keeps the failure catchable by a script recover()
// while still reporting loudly at the top level.
func trap(format string, args ...any) {
	panic(&runtime.Panic{Value: fmt.Sprintf("reflect: "+format, args...)})
}

// plain panics like trap but without the `reflect:` prefix — some
// reflect runtime panics (`reflect.Value.Convert: ...`,
// `reflect.Value.Slice: ...`) carry their own spelling.
func plain(format string, args ...any) {
	panic(&runtime.Panic{Value: fmt.Sprintf(format, args...)})
}

// asRValue unwraps a script argument to its facade value: a GoValue
// boxing an *RValue returns the facade object itself.
func asRValue(v runtime.Value) *RValue {
	return asGo[*RValue](v)
}

// asRType unwraps a script argument to its facade type.
func asRType(v runtime.Value) *RType {
	return asGo[*RType](v)
}

// asGo unwraps a script argument's GoValue payload to facade type T.
func asGo[T any](v runtime.Value) T {
	var zero T
	if gv, ok := runtime.Unwrap(v).(*runtime.GoValue); ok {
		if t, ok := gv.V.(T); ok {
			return t
		}
	}
	return zero
}

// ---- package-level reflect functions ----

func (e *Env) valueOf(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.ValueOf needs 1 arg, got %d", len(args))
	}
	return e.boxValue(e.valueOfValue(vc, args[0])), nil
}

// boxValue wraps an RValue as a script reflect.Value: tagging the box
// with the Value typedef keeps the declared type on an inferred slot
// (`v := reflect.ValueOf(x)`), so `&v` reads as *reflect.Value — a
// struct pointer with methods — not an anonymous pointer's pointer.
func (e *Env) boxValue(rv *RValue) runtime.Value {
	return &runtime.Named{Typ: e.valueTD, V: &runtime.GoValue{V: rv}}
}

// valueOfValue is ValueOf over a raw runtime value.
func (e *Env) valueOfValue(vc runtime.VMCaller, v runtime.Value) *RValue {
	if v == nil || v == runtime.NIL {
		return &RValue{e: e, vc: vc}
	}
	switch x := v.(type) {
	case *runtime.FieldRef:
		if _, ok := runtime.Deref(x); !ok {
			// &e.Offset of a host struct
			if f := runtime.HostField(x); f.CanAddr() && f.CanInterface() {
				return &RValue{e: e, vc: vc, rv: f.Addr()}
			}
		}
	case *runtime.IfaceNil:
		// an interface holding nil has no dynamic type — but a typed
		// nil boxed into one keeps its concrete type: ValueOf sees a
		// nil *byte Value, not the zero Value.
		if td := runtime.BoxedNilTyp(x); td != nil {
			return &RValue{e: e, vc: vc, val: &runtime.TypedNil{Typ: td}, td: td}
		}
		return &RValue{e: e, vc: vc}
	case *runtime.Named:
		if gv, ok := x.V.(*runtime.GoValue); ok && !scriptDeclared(e.peelAlias(x.Typ)) {
			if rv, ok := gv.V.(*RValue); ok {
				// a tagged facade box (reflect.Value{}) reflects to a real
				// reflect.Value struct, like the GoValue arm below
				return &RValue{e: e, vc: vc, rv: reflect.ValueOf(reflect.ValueOf(rv))}
			}
			// a tagged host box (host composite literal T{}): the box
			// holds *T so the value reads as T, not *T. ValueOf copies
			// its argument like Go — re-boxing through Interface drops
			// the pointer's addressability (CanSet/CanAddr false, Set
			// panics) instead of handing back the script's live host
			// object.
			rv := reflect.ValueOf(gv.V)
			if rv.IsValid() && rv.Kind() == reflect.Pointer && !rv.IsNil() {
				rv = reflect.ValueOf(rv.Elem().Interface())
			}
			return &RValue{e: e, vc: vc, rv: rv}
		}
		// a tag on a script payload keeps its declared type — fall
		// through to the copy-and-td path below (Interface must hand
		// the named value back for TypeAssert/%T).
	case *runtime.GoValue:
		if rv, ok := x.V.(*RValue); ok {
			// reflecting a facade value itself yields Go's reflect.Value
			// struct (typ/ptr/flag), not the facade implementation struct
			// and not the script value it views
			return &RValue{e: e, vc: vc, rv: reflect.ValueOf(reflect.ValueOf(rv))}
		}
		if rt, ok := x.V.(*RType); ok {
			// a boxed facade reflect.Type reflects like gc's *rtype:
			// a host-backed type views its real descriptor (Type() =
			// *reflect.rtype and Interface() hands the type back);
			// a script-typed one has no host descriptor — keep it a
			// script value stamped with the impl type's spelling.
			if rt.rt != nil {
				return &RValue{e: e, vc: vc, rv: reflect.ValueOf(rt.rt)}
			}
			return &RValue{e: e, vc: vc, val: x, td: rtypeImplTd}
		}
		if x.V == nil {
			return &RValue{e: e, vc: vc}
		}
		return &RValue{e: e, vc: vc, rv: reflect.ValueOf(x.V)}
	}
	if _, _, ok := runtime.HostNamedPayload(v); ok {
		// a raw host named scalar a host call or bound constant produced
		// (time.Second, 2*time.Second) has no script typedef — reflect
		// over the host value itself, as for a boxed one.
		return &RValue{e: e, vc: vc, rv: reflect.ValueOf(v)}
	}
	// reflect.ValueOf copies its argument into the interface — a script
	// struct must be snapshotted, or later script writes leak into the
	// stored value (slices/maps/pointers keep sharing, like Go).
	return &RValue{e: e, vc: vc, val: runtime.Copy(v), td: typeOfValue(e, v)}
}

// scriptDeclared reports whether td is a type of its own that a script
// declares, as `type T time.Time` does. It has the fields of the type it is
// made from and none of its methods.
func scriptDeclared(td *runtime.TypeDef) bool {
	return td != nil && td.File != nil && td.HostNew == nil && !td.IfaceBase &&
		td.Kind != runtime.KindInterface && td.Kind != runtime.KindPointer && td.Kind != runtime.KindAlias
}

func (e *Env) typeOf(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.TypeOf needs 1 arg, got %d", len(args))
	}
	rv := e.valueOfValue(vc, args[0])
	if !rv.IsValid() {
		// reflect.TypeOf(nil) == nil — produce the interface nil, not
		// an invalid facade object, so `t == nil` checks work.
		return runtime.NIL, nil
	}
	return &runtime.GoValue{V: rv.Type()}, nil
}

func (e *Env) indirect(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.Indirect needs 1 arg, got %d", len(args))
	}
	v := asRValue(args[0])
	if v == nil {
		return nil, fmt.Errorf("reflect.Indirect: arg is %T, not a reflect.Value", args[0])
	}
	// Indirect dereferences exactly once like Go (v.Elem() when ptr) —
	// looping would skip one indirection too many for **T.
	out := v
	if out.Kind() == reflect.Ptr {
		out = out.Elem()
	}
	return &runtime.GoValue{V: out}, nil
}

func (e *Env) new_(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.New needs 1 arg, got %d", len(args))
	}
	t := asRType(args[0])
	if t == nil {
		return nil, fmt.Errorf("reflect.New: arg is %T, not a reflect.Type", args[0])
	}
	if t.rt != nil && hostSliceType(t.td) == nil {
		// a struct or number type that scripts can name gets the variable new(T)
		// gives, whose values compare like those of any other variable
		twin := e.variableTwin(t.rt)
		if twin == nil {
			return e.boxValue(&RValue{e: e, vc: vc, rv: reflect.New(t.rt)}), nil
		}
		t = &RType{e: e, td: twin}
	}
	// a pointer is a cell; New(t) is the cell holding t's zero, typed
	// like new(T) so a store through it (`*p = []string{...}` in a
	// pointer-receiver UnmarshalJSON) keeps T's identity and methods.
	ptd := &runtime.TypeDef{Kind: runtime.KindPointer, Elem: t.td,
		Anon: &ast.StarExpr{X: e.exprOf(t.td)}}
	runtime.SetElemTag(ptd, nil)
	return e.boxValue(&RValue{e: e, vc: vc, val: &runtime.Cell{Elem: e.zeroOf(vc, t.td), Typ: t.td}, td: ptd}), nil
}

// variableTwin returns the typedef that scripts use for the host struct or
// basic type rt, or nil when they have none.
func (e *Env) variableTwin(rt reflect.Type) *runtime.TypeDef {
	if e.h.HostTwin == nil || rt.Name() == "" || rt.PkgPath() == "" {
		return nil
	}
	td := e.h.HostTwin(rt)
	if td == nil {
		return nil
	}
	if td.Kind == runtime.KindNamedBasic && (rt.Kind() <= reflect.Complex128 || rt.Kind() == reflect.String) {
		return td // time.Duration
	}
	if rt.Kind() != reflect.Struct || td.HostNew == nil {
		return nil
	}
	if t := reflect.TypeOf(td.HostNew()); t != rt && t != reflect.PointerTo(rt) {
		return nil
	}
	return td
}

func (e *Env) zero(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.Zero needs 1 arg, got %d", len(args))
	}
	t := asRType(args[0])
	if t == nil {
		return nil, fmt.Errorf("reflect.Zero: arg is %T, not a reflect.Type", args[0])
	}
	if t.rt != nil && hostSliceType(t.td) == nil {
		return e.boxValue(&RValue{e: e, vc: vc, rv: reflect.Zero(t.rt)}), nil
	}
	return e.boxValue(&RValue{e: e, vc: vc, val: e.zeroOf(vc, t.td), td: t.td}), nil
}

// zeroOf produces t's zero: delegate to the VM's zero when a caller is
// bound (it honors HostNew and co. via runtime.Zero anyway).
func (e *Env) zeroOf(vc runtime.Zeroer, td *runtime.TypeDef) runtime.Value {
	if vc != nil && td != nil && td.HostNew == nil {
		if z := vc.Zero(td); z != nil {
			return z
		}
	}
	return runtime.Zero(td)
}

func (e *Env) ptrTo(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	return e.typeCtorOf("reflect.PtrTo", args, reflect.PointerTo,
		runtime.KindPointer, &ast.StarExpr{})
}

func (e *Env) sliceOf(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	return e.typeCtorOf("reflect.SliceOf", args, reflect.SliceOf,
		runtime.KindSlice, &ast.ArrayType{})
}

// typeCtorOf shares PtrTo/SliceOf: one RType arg, host reflect ctor
// when the type is host-backed, else a script typedef with `anon` as
// its spelling (its wrapper field filled below). A slice of reflect.Value
// or reflect.Type is the script's own: a host one would hold the types that
// stand in for them.
func (e *Env) typeCtorOf(name string, args []runtime.Value, host func(reflect.Type) reflect.Type,
	kind runtime.TypeKind, anon ast.Expr) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s needs 1 arg, got %d", name, len(args))
	}
	t := asRType(args[0])
	if t == nil {
		return nil, fmt.Errorf("%s: arg is %T, not a reflect.Type", name, args[0])
	}
	if t.rt != nil && (kind == runtime.KindPointer || e.facadeRT[t.td] == nil) {
		return &runtime.GoValue{V: e.hostTypeOf(host(t.rt))}, nil
	}
	switch a := anon.(type) {
	case *ast.StarExpr:
		a.X = e.exprOf(t.td)
	case *ast.ArrayType:
		a.Elt = e.exprOf(t.td)
	}
	td := &runtime.TypeDef{Kind: kind, Elem: t.td, Anon: anon}
	runtime.SetElemTag(td, nil)
	return &runtime.GoValue{V: e.rtypeOf(td)}, nil
}

func (e *Env) mapOf(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.MapOf needs 2 args, got %d", len(args))
	}
	k, v := asRType(args[0]), asRType(args[1])
	if k == nil || v == nil {
		return nil, fmt.Errorf("reflect.MapOf: args must be reflect.Type")
	}
	if k.rt != nil && v.rt != nil && e.facadeRT[k.td] == nil && e.facadeRT[v.td] == nil {
		return &runtime.GoValue{V: e.hostTypeOf(reflect.MapOf(k.rt, v.rt))}, nil
	}
	mtd := &runtime.TypeDef{Kind: runtime.KindMap, Elem: v.td,
		Anon: &ast.MapType{Key: e.exprOf(k.td), Value: e.exprOf(v.td)}}
	runtime.SetElemTag(mtd, k.td)
	return &runtime.GoValue{V: e.internT(e.keyOf(mtd), &RType{td: mtd, keyTd: k.td})}, nil
}

// funcOf implements reflect.FuncOf. The host builds a func type whose
// parameters and results are all host types.
func (e *Env) funcOf(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("reflect.FuncOf needs 3 args, got %d", len(args))
	}
	in, err := rtypesOf(args[0])
	if err != nil {
		return nil, err
	}
	out, err := rtypesOf(args[1])
	if err != nil {
		return nil, err
	}
	variadic, _ := runtime.Unwrap(args[2]).(bool)
	if variadic && (len(in) == 0 || in[len(in)-1].Kind() != reflect.Slice) {
		panic(&runtime.Panic{Value: "reflect.FuncOf: last arg of variadic func must be slice"})
	}
	return &runtime.GoValue{V: e.funcTypeOf(in, out, variadic)}, nil
}

// funcTypeOf returns the func type with the parameters in and results out.
func (e *Env) funcTypeOf(in, out []*RType, variadic bool) *RType {
	if ins, outs := hostTypes(in), hostTypes(out); len(ins) == len(in) && len(outs) == len(out) {
		return e.hostTypeOf(reflect.FuncOf(ins, outs, variadic))
	}
	ft := &ast.FuncType{Params: &ast.FieldList{}}
	for i, t := range in {
		x := e.rtypeExpr(t)
		if variadic && i == len(in)-1 {
			x = &ast.Ellipsis{Elt: e.rtypeExpr(t.Elem())}
		}
		ft.Params.List = append(ft.Params.List, &ast.Field{Type: x})
	}
	if len(out) > 0 {
		ft.Results = &ast.FieldList{}
		for _, t := range out {
			ft.Results.List = append(ft.Results.List, &ast.Field{Type: e.rtypeExpr(t)})
		}
	}
	td := &runtime.TypeDef{Kind: runtime.KindFunc, Anon: ft}
	runtime.SetFuncTag(td, rtypeTags(in), rtypeTags(out), variadic)
	return e.internT(e.keyOf(td), &RType{td: td, in: in, out: out})
}

// rtypesOf returns the elements of x, a []reflect.Type.
func rtypesOf(x runtime.Value) ([]*RType, error) {
	switch x := runtime.Unwrap(x).(type) {
	case *runtime.Slice:
		ts := make([]*RType, x.Len())
		for i := range ts {
			if ts[i] = asRType(x.Elem(int64(i))); ts[i] == nil {
				return nil, fmt.Errorf("reflect.FuncOf: element %d is %T, not a reflect.Type", i, x.Elem(int64(i)))
			}
		}
		return ts, nil
	case runtime.Nil, *runtime.TypedNil:
		return nil, nil
	default:
		return nil, fmt.Errorf("reflect.FuncOf: arg is %T, not a []reflect.Type", x)
	}
}

// hostTypes returns the host types among ts.
func hostTypes(ts []*RType) []reflect.Type {
	var rts []reflect.Type
	for _, t := range ts {
		if t.rt != nil {
			rts = append(rts, t.rt)
		}
	}
	return rts
}

// rtypeTags returns the tags that identify ts.
func rtypeTags(ts []*RType) []string {
	tags := make([]string, len(ts))
	for i, t := range ts {
		if t.td == nil {
			tags[i] = hostTypeSpelling(t.rt)
		} else {
			tags[i] = runtime.TypeTag(t.td)
		}
	}
	return tags
}

// rtypeExpr spells t as a type expression to print and compare, a host type
// as a mere name.
func (e *Env) rtypeExpr(t *RType) ast.Expr {
	if t.td == nil && t.rt != nil {
		return ast.NewIdent(hostTypeSpelling(t.rt))
	}
	return e.exprOf(t.td)
}

func (e *Env) chanOf(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.ChanOf needs 2 args, got %d", len(args))
	}
	t := asRType(args[1])
	if t == nil {
		return nil, fmt.Errorf("reflect.ChanOf: arg 1 is %T, not a reflect.Type", args[1])
	}
	if t.rt != nil {
		if dir, ok := dirOf(args[0]); ok {
			return &runtime.GoValue{V: e.hostTypeOf(reflect.ChanOf(dir, t.rt))}, nil
		}
	}
	// direction is part of the type — it rides on the Anon ChanType.
	adir := ast.RECV | ast.SEND
	if dir, ok := dirOf(args[0]); ok {
		switch dir {
		case reflect.RecvDir:
			adir = ast.RECV
		case reflect.SendDir:
			adir = ast.SEND
		}
	}
	ctd := &runtime.TypeDef{Kind: runtime.KindChan, Elem: t.td,
		Anon: &ast.ChanType{Dir: adir, Value: e.exprOf(t.td)}}
	runtime.SetElemTag(ctd, nil)
	return &runtime.GoValue{V: e.rtypeOf(ctd)}, nil
}

func (e *Env) arrayOf(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.ArrayOf needs 2 args, got %d", len(args))
	}
	n, t := intOf(args[0]), asRType(args[1])
	if t == nil {
		return nil, fmt.Errorf("reflect.ArrayOf: arg 1 is %T, not a reflect.Type", args[1])
	}
	if n < 0 {
		panic(&runtime.Panic{Value: "reflect: negative length"})
	}
	if t.rt != nil {
		return &runtime.GoValue{V: e.hostTypeOf(reflect.ArrayOf(int(n), t.rt))}, nil
	}
	mtd := &runtime.TypeDef{Kind: runtime.KindArray, Elem: t.td,
		Anon: &ast.ArrayType{Len: &ast.BasicLit{Kind: token.INT, Value: strconv.FormatInt(n, 10)},
			Elt: e.exprOf(t.td)}}
	runtime.SetElemTag(mtd, nil)
	return &runtime.GoValue{V: e.internT(e.keyOf(mtd), &RType{td: mtd, isArray: true, alen: int(n)})}, nil
}

// makeFunc implements reflect.MakeFunc: the produced func value
// dispatches calls to the `func([]reflect.Value) []reflect.Value`
// callback, packing the arguments into one RValue slice and unpacking
// the callback's results to runtime values. Host-typed signatures go
// through reflect.MakeFunc so the callback sees real reflect.Values.
func (e *Env) makeFunc(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.MakeFunc needs 2 args, got %d", len(args))
	}
	t := asRType(args[0])
	if t == nil {
		panic(&runtime.Panic{Value: "reflect: MakeFunc: type must be a reflect.Type"})
	}
	if t.Kind() != reflect.Func {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect: MakeFunc: type must be a func type: %s", t.String())})
	}
	// fn is the `func([]reflect.Value) []reflect.Value` callback — a
	// plain callable, not a reflect.Value.
	callee := runtime.Unwrap(args[1])
	if kindOfValue(callee) != reflect.Func {
		panic(&runtime.Panic{Value: "reflect: MakeFunc: fn must be a function"})
	}
	// A variadic signature hands the callback its variadic tail as ONE
	// []T Value — nil when a direct call passes no extras, the caller's
	// own slice for `f(xs...)` — never as flat arguments.
	numIn := t.NumIn()
	variadic := t.IsVariadic()
	var sliceT, elemT *RType
	if variadic {
		sliceT = t.In(numIn - 1)
		elemT = sliceT.Elem()
	}
	var produced *RValue
	var varIn int
	var varSlice *runtime.TypeDef
	if variadic {
		varIn, varSlice = numIn, sliceT.td
	}
	bf := &runtime.BuiltinFunc{
		Name: makeFuncName,
		Typ:  t.td,
		// a trailing `xs...` must reach the callback as the caller's
		// slice, not a copy, so the VM keeps the Spread marker.
		Forwards: variadic,
		// the signature survives on the builtin: once the func crosses
		// an `any`, Value.Call has no FuncType to fold the tail from.
		VarIn:    varIn,
		VarSlice: varSlice,
		Fn: func(callVc runtime.VMCaller, cargs []runtime.Value) (runtime.Value, error) {
			// spread is the variadic slice itself when the call carried
			// `xs...` (Value.Call/CallSlice pack one the same way); a
			// marker anywhere else is not valid Go.
			var spread *runtime.Slice
			if n := len(cargs); variadic && n > 0 {
				if sp, ok := cargs[n-1].(*runtime.Spread); ok {
					if n != numIn {
						return nil, fmt.Errorf("reflect.MakeFunc: unsupported spread argument")
					}
					if !sp.Nil {
						spread = sp.S
					}
					cargs = cargs[:n-1]
				}
			}
			ins := make([]*RValue, len(cargs))
			for i, a := range cargs {
				var rv *RValue
				if rv = asRValue(a); rv == nil {
					// bare script values borrow the declared param type
					// so the signature check sees `func()` not `<unnamed>`.
					var pt *runtime.TypeDef
					switch {
					case variadic && i >= numIn-1:
						pt = elemT.td
					case i < numIn:
						if rt := t.In(i); rt != nil {
							pt = rt.td
						}
					}
					rv = e.wrap(callVc, materializeArg(callVc, a, pt), nil, pt)
				}
				ins[i] = rv
			}
			// args is the callback's argument list: the variadic extras
			// fold into the one slice Value of the declared []T param.
			args := ins
			if spread == nil && produced != nil {
				// Go's MakeFunc'd funcs enforce the declared signature —
				// `reflect: Call with too few/too many input arguments`.
				produced.checkCallArgs(ins, false)
			}
			if variadic {
				fixed, tail := ins, ins[len(ins):]
				if spread == nil {
					if len(ins) < numIn-1 {
						return nil, fmt.Errorf("reflect.MakeFunc: got %d arguments, want at least %d", len(ins), numIn-1)
					}
					fixed, tail = ins[:numIn-1], ins[numIn-1:]
				}
				packed := e.packVariadic(callVc, sliceT, tail, spread)
				args = append(fixed[:len(fixed):len(fixed)], packed)
				if spread != nil && produced != nil {
					produced.checkCallArgs(args, true)
				}
			}
			inSlice := runtime.NewSlice(make([]runtime.Value, len(args)), nil)
			for i, rv := range args {
				inSlice.SetElem(int64(i), &runtime.GoValue{V: rv})
			}
			r, err := callVc.Call(callee, []runtime.Value{inSlice})
			if err != nil {
				return nil, err
			}
			raw := runtime.Unwrap(r)
			var outElems []runtime.Value
			if tn, ok := raw.(*runtime.TypedNil); ok && tn.Typ != nil && tn.Typ.Kind == runtime.KindSlice {
				outElems = nil // `return nil` — an empty out list
			} else if raw == runtime.NIL {
				outElems = nil
			} else {
				outs, ok := raw.(*runtime.Slice)
				if !ok || outs == nil {
					return nil, fmt.Errorf("reflect.MakeFunc: callback returned %T, not []reflect.Value", r)
				}
				outElems = outs.Elems()
			}
			// Go checks the callback's outputs against the produced
			// func's signature as the call returns: the count must
			// match exactly and every out must be assignable to the
			// declared type (`return nil` counts as zero outs).
			if len(outElems) != t.NumOut() {
				plain("reflect: wrong return count from function created by MakeFunc")
			}
			for i, el := range outElems {
				if rv := asRValue(el); rv != nil {
					if !rv.IsValid() {
						plain("reflect: function created by MakeFunc using closure returned zero Value")
					}
					xt := rv.Type()
					if ot := t.Out(i); ot != nil && xt != nil && !xt.AssignableTo(ot) {
						plain("reflect.MakeFunc: value of type %s is not assignable to type %s", xt.String(), ot.String())
					}
				}
			}
			vals := make([]runtime.Value, len(outElems))
			for i, el := range outElems {
				if rv := asRValue(el); rv != nil {
					vals[i] = rv.slotVal(t.Out(i))
				} else {
					vals[i] = el
				}
			}
			switch len(vals) {
			case 0:
				return runtime.NIL, nil
			case 1:
				return vals[0], nil
			}
			return &runtime.Tuple{Elems: vals}, nil
		},
	}
	var fn runtime.Value = bf
	if t.td != nil && t.td.Name != "" {
		fn = runtime.Tag(t.td, bf)
	}
	produced = e.wrap(vc, fn, nil, t.td)
	return &runtime.GoValue{V: produced}, nil
}

// materializeArg gives an untyped constant argument of a MakeFunc'd call
// (`f("a", 1)`) the declared parameter type — or its default type for
// an interface or unresolved parameter — so the callback's typed
// accessors (String, Int, Len) read a value, not the constant box.
func materializeArg(vc runtime.VMCaller, a runtime.Value, td *runtime.TypeDef) runtime.Value {
	u, ok := a.(*runtime.UConst)
	if !ok {
		return a
	}
	if td != nil && td.Kind != runtime.KindInterface {
		if cv, err := vc.Convert(td, a); err == nil {
			return cv
		}
	}
	if x, err := runtime.UConstNative(u); err == nil {
		return normVal(x)
	}
	return a
}

// makeFuncName names the BuiltinFunc reflect.MakeFunc produces, so
// Value.Call/CallSlice can tell a variadic one that takes its tail as
// a Spread marker (see [Env.makeFunc]).
const makeFuncName = "MakeFunc"

// packVariadic builds the single []T Value a variadic MakeFunc'd func's
// callback gets for its variadic parameter (sliceT): the caller's own
// slice when the call spread one (`f(xs...)`, CallSlice — the callback
// aliases it, as in Go), else a fresh slice of the extra arguments in
// tail, nil when there are none (a direct call `f(a)` passes a nil
// slice).
func (e *Env) packVariadic(vc runtime.VMCaller, sliceT *RType, tail []*RValue, spread *runtime.Slice) *RValue {
	if sliceT.rt != nil {
		// host-typed signature (reflect.TypeOf(fmt.Sprintf)): the
		// callback sees a real host slice.
		var xs []any
		if spread != nil {
			if spread.Virtual() {
				trap("MakeFunc: cannot pass a zero-size-element slice to a host-typed signature")
			}
			xs = append(xs, spread.Elems()...)
		} else {
			for _, rv := range tail {
				xs = append(xs, rv.ifaceVal())
			}
		}
		if spread == nil && len(xs) == 0 {
			return e.wrapHost(vc, reflect.Zero(sliceT.rt))
		}
		hv := reflect.MakeSlice(sliceT.rt, len(xs), len(xs))
		for i, x := range xs {
			hx, err := toHost(x, sliceT.rt.Elem(), e)
			if err != nil {
				trap("MakeFunc: %s", err)
			}
			hv.Index(i).Set(hx)
		}
		return e.wrapHost(vc, hv)
	}
	var val runtime.Value
	switch {
	case spread != nil:
		val = spread
	case len(tail) == 0:
		val = &runtime.TypedNil{Typ: sliceT.td}
	default:
		elems := make([]runtime.Value, len(tail))
		for i, rv := range tail {
			elems[i] = rv.slotVal(e.elemRType(sliceT.td))
		}
		val = runtime.NewSlice(elems, sliceT.td)
	}
	return e.wrap(vc, val, nil, sliceT.td)
}

func (e *Env) makeSlice(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("reflect.MakeSlice needs 3 args, got %d", len(args))
	}
	t, l, c := asRType(args[0]), int(intOf(args[1])), int(intOf(args[2]))
	if t == nil {
		return nil, fmt.Errorf("reflect.MakeSlice: arg 0 is %T, not a reflect.Type", args[0])
	}
	if t.rt != nil {
		made := reflect.MakeSlice(t.rt, l, c)
		if hostSliceType(t.td) != nil {
			return e.boxValue(e.wrap(vc, runtime.Tag(t.td, &runtime.GoValue{V: made.Interface()}), nil, t.td)), nil
		}
		return e.boxValue(&RValue{e: e, vc: vc, rv: made}), nil
	}
	if t.Kind() != reflect.Slice {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.MakeSlice of non-slice type %s", t.String())})
	}
	if l < 0 {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.MakeSlice: negative len %d", l)})
	}
	if c < 0 {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.MakeSlice: negative cap %d", c)})
	}
	if l > c {
		panic(&runtime.Panic{Value: fmt.Sprintf("reflect.MakeSlice: len %d greater than cap %d", l, c)})
	}
	et := e.elemOf(t.td)
	// the requested cap lands in the Go backing so Cap() reports it
	if runtime.ByteTyp(e.peelAlias(et)) {
		return e.boxValue(&RValue{e: e, vc: vc, val: runtime.NewByteSlice(make([]byte, l, c), t.td), td: t.td}), nil
	}
	// the elements between len and cap are zeros too: SetLen reaches them
	elems := make([]runtime.Value, c)
	for i := range elems {
		elems[i] = e.zeroOf(vc, et)
	}
	return e.boxValue(&RValue{e: e, vc: vc, val: runtime.NewSlice(elems[:l], t.td), td: t.td}), nil
}

func (e *Env) makeMap(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.MakeMap needs 1 arg, got %d", len(args))
	}
	return e.makeMapN(vc, args[0], 0)
}

func (e *Env) makeMapWithSize(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.MakeMapWithSize needs 2 args, got %d", len(args))
	}
	return e.makeMapN(vc, args[0], int(intOf(args[1])))
}

func (e *Env) makeMapN(vc runtime.VMCaller, arg runtime.Value, n int) (runtime.Value, error) {
	t := asRType(arg)
	if t == nil {
		return nil, fmt.Errorf("reflect.MakeMap: arg is %T, not a reflect.Type", arg)
	}
	if t.rt != nil {
		var rv reflect.Value
		if n > 0 {
			rv = reflect.MakeMapWithSize(t.rt, n)
		} else {
			rv = reflect.MakeMap(t.rt)
		}
		return e.boxValue(&RValue{e: e, vc: vc, rv: rv}), nil
	}
	return e.boxValue(&RValue{e: e, vc: vc, val: vc.NewMap(t.td), td: t.td}), nil
}

func (e *Env) makeChan(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.MakeChan needs 2 args, got %d", len(args))
	}
	t, n := asRType(args[0]), int(intOf(args[1]))
	if t == nil {
		return nil, fmt.Errorf("reflect.MakeChan: arg 0 is %T, not a reflect.Type", args[0])
	}
	switch {
	case t.Kind() != reflect.Chan:
		panic(&runtime.Panic{Value: "reflect.MakeChan of non-chan type"})
	case n < 0:
		panic(&runtime.Panic{Value: "reflect.MakeChan: negative buffer size"})
	case t.ChanDir() != reflect.BothDir:
		panic(&runtime.Panic{Value: "reflect.MakeChan: unidirectional channel type"})
	}
	if t.rt != nil {
		return e.boxValue(&RValue{e: e, vc: vc, rv: reflect.MakeChan(t.rt, n)}), nil
	}
	return e.boxValue(&RValue{e: e, vc: vc, val: &runtime.Chan{C: make(chan runtime.Value, n), Typ: t.td}, td: t.td}), nil
}

func byteAppendBase(sl *runtime.Slice, elem *runtime.TypeDef) ([]byte, bool) {
	if bs, ok := sl.Bytes(); ok {
		return bs, true
	}
	// sliceView normalizes a typed nil to an empty eager header. A nil
	// byte slice appends through the same compact backing rule as a
	// live one; an empty non-nil eager backing still has an identity to
	// preserve, so only the nil normalization takes this path.
	if sl.Len() == 0 && sl.Elems() == nil && runtime.ByteTyp(elem) {
		return nil, true
	}
	return nil, false
}

func (e *Env) boxSliceResult(vc runtime.VMCaller, s *RValue, out *runtime.Slice) runtime.Value {
	var val runtime.Value = out
	if n, ok := s.get().(*runtime.Named); ok {
		val = &runtime.Named{Typ: n.Typ, V: out}
	}
	return e.boxValue(&RValue{e: e, vc: vc, val: val, td: s.td})
}

// appended is append(sl, elems...). A fresh backing array holds zeros past
// its length, which a later reslice reaches.
func (e *Env) appended(vc runtime.VMCaller, sl *runtime.Slice, elems []runtime.Value) *runtime.Slice {
	old := sl.Elems()
	out := append(old, elems...)
	if cap(out) != cap(old) {
		et := e.elemOf(sl.Typ)
		spare := out[len(out):cap(out)]
		for i := range spare {
			spare[i] = e.zeroOf(vc, et)
		}
	}
	return runtime.NewSlice(out, sl.Typ)
}

func (e *Env) append_(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("reflect.Append needs at least 1 arg, got %d", len(args))
	}
	s := asRValue(args[0])
	if s == nil {
		return nil, fmt.Errorf("reflect.Append: arg 0 is %T, not a reflect.Value", args[0])
	}
	elems := make([]runtime.Value, 0, len(args)-1)
	xvs := make([]*RValue, 0, len(args)-1)
	for _, a := range args[1:] {
		rv := asRValue(a)
		if rv == nil {
			return nil, fmt.Errorf("reflect.Append: arg is %T, not a reflect.Value", a)
		}
		xvs = append(xvs, rv)
		elems = append(elems, rv.slotVal(e.elemRType(s.td)))
	}
	if s.host() {
		if s.rv.Kind() != reflect.Slice {
			// Go checks the kind before touching the elements — let
			// reflect.Append raise its own 'unknown method' panic.
			reflect.Append(s.rv)
		}
		s.mustBeExportedArg()
		for _, x := range xvs {
			x.mustBeExported("Set")
		}
		in := make([]reflect.Value, len(elems))
		for i, el := range elems {
			rv, err := toHost(el, s.rv.Type().Elem(), e)
			if err != nil {
				return nil, fmt.Errorf("reflect.Append: %w", err)
			}
			in[i] = rv
		}
		return e.boxValue(&RValue{e: e, vc: vc, rv: reflect.Append(s.rv, in...)}), nil
	}
	// Go's MustBe(Slice) rejects every other kind — arrays included —
	// with 'reflect: call of unknown method on X Value'.
	if s.Kind() != reflect.Slice {
		trap("call of unknown method on %s Value", s.kindStr())
	}
	s.mustBeExportedArg()
	for _, x := range xvs {
		x.mustBeExported("Set")
	}
	// nil and named slices normalize to a slice header like every other
	// slice accessor — a nil slice appends into fresh backing, and the
	// result keeps the declared type's tag.
	sl := s.sliceView()
	// Go's internal grow assigns each arg to the slice's element type —
	// a mismatched arg dies as 'reflect.Set: value of type X is not
	// assignable to type Y' before anything is appended.
	etd := e.elemOf(s.td)
	if etd != nil {
		et := e.rtypeOf(etd)
		for _, xv := range xvs {
			xt := xv.Type()
			if xt != nil && !xt.AssignableTo(et) {
				plain("reflect.Set: value of type %s is not assignable to type %s", xt.String(), et.String())
			}
		}
	}
	// append into the live backing: spare capacity is reused, so writes
	// through the result's elements land in the caller's array like Go.
	var out *runtime.Slice
	if bs, ok := byteAppendBase(sl, etd); ok {
		extra := make([]byte, len(elems))
		for i, e := range elems {
			b, ok := runtime.ByteOf(e)
			if !ok {
				plain("reflect.Set: value is not assignable to type uint8")
			}
			extra[i] = b
		}
		out = runtime.AppendByteSlice(bs, extra, sl.Typ, false)
	} else {
		out = e.appended(vc, sl, elems)
	}
	return e.boxSliceResult(vc, s, out), nil
}

func (e *Env) appendSlice(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.AppendSlice needs 2 args, got %d", len(args))
	}
	s, t := asRValue(args[0]), asRValue(args[1])
	if s == nil || t == nil {
		return nil, fmt.Errorf("reflect.AppendSlice: args must be reflect.Value")
	}
	if s.host() && t.host() {
		if s.rv.Kind() != reflect.Slice || t.rv.Kind() != reflect.Slice {
			// Go checks both kinds before copying — let AppendSlice
			// raise its own 'unknown method' panic.
			reflect.AppendSlice(s.rv, t.rv)
		}
		s.mustBeExportedArg()
		t.mustBeExportedArg()
		return e.boxValue(&RValue{e: e, vc: vc, rv: reflect.AppendSlice(s.rv, t.rv)}), nil
	}
	// Go's MustBe(Slice) fires on either operand before copying —
	// 'reflect: call of unknown method on X Value' names the bad kind.
	if s.Kind() != reflect.Slice {
		trap("call of unknown method on %s Value", s.kindStr())
	}
	if t.Kind() != reflect.Slice {
		trap("call of unknown method on %s Value", t.kindStr())
	}
	// nil and named slices normalize to slice headers like Append — a
	// nil source appends nothing.
	sl, tl := s.sliceView(), t.sliceView()
	// Go requires identical element types — 'reflect.AppendSlice:
	// uint8 != int' names dst-elem first.
	detd, setd := e.elemOf(s.td), e.elemOf(t.td)
	if detd != nil && setd != nil {
		dt, st := e.rtypeOf(detd), e.rtypeOf(setd)
		if dt.key != st.key {
			plain("reflect.AppendSlice: %s != %s", dt.String(), st.String())
		}
	}
	s.mustBeExportedArg()
	t.mustBeExportedArg()
	var out *runtime.Slice
	if bs, ok := byteAppendBase(sl, detd); ok {
		add := make([]byte, 0, tl.Len())
		if tb, tok := tl.Bytes(); tok {
			add = tb
		} else {
			for i := int64(0); i < tl.Len(); i++ {
				b, ok := runtime.ByteOf(tl.Elem(i))
				if !ok {
					plain("reflect.Set: value is not assignable to type uint8")
				}
				add = append(add, b)
			}
		}
		out = runtime.AppendByteSlice(bs, add, sl.Typ, true)
	}
	if out == nil {
		elems := make([]runtime.Value, len(tl.Elems()))
		for i, el := range tl.Elems() {
			elems[i] = runtime.Copy(el)
		}
		out = e.appended(vc, sl, elems)
	}
	return e.boxSliceResult(vc, s, out), nil
}

func (e *Env) copy_(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.Copy needs 2 args, got %d", len(args))
	}
	d, s := asRValue(args[0]), asRValue(args[1])
	if d == nil || s == nil {
		return nil, fmt.Errorf("reflect.Copy: args must be reflect.Value")
	}
	if d.host() && s.host() {
		if d.Kind() == reflect.Slice || d.Kind() == reflect.Array {
			d.mustBeExportedArg()
			s.mustBeExportedArg()
		}
		return int64(reflect.Copy(d.rv, s.rv)), nil
	}
	// Go's checks, in order: the destination must be a slice or an
	// addressable array, the source a slice/array (or a string into a
	// byte destination), and only then does the copy run.
	dk := d.Kind()
	if dk != reflect.Slice && dk != reflect.Array {
		trap("call of reflect.Copy on %s Value", d.kindStr())
	}
	if dk == reflect.Array && !d.CanAddr() {
		trap("unknown method using unaddressable value")
	}
	sk := s.Kind()
	if sk != reflect.Slice && sk != reflect.Array && sk != reflect.String {
		trap("call of reflect.Copy on %s Value", s.kindStr())
	}
	d.mustBeExportedArg()
	s.mustBeExportedArg()
	// nil and named slices normalize to slice headers like Append —
	// copying to or from a nil slice copies zero elements.
	ds := d.sliceView()
	if db, dok := ds.Bytes(); dok {
		if sk == reflect.String {
			str, _ := runtime.Unwrap(s.get()).(string)
			return int64(copy(db, str)), nil
		}
		if sv, ok := runtime.Unwrap(s.get()).(*runtime.Slice); ok {
			if sb, sok := sv.Bytes(); sok {
				return int64(copy(db, sb)), nil
			}
		}
	}
	var ss []runtime.Value
	switch sv := runtime.Unwrap(s.get()).(type) {
	case *runtime.Slice:
		// element types must be identical — 'reflect.Copy: uint8 != int'
		// names dst-elem first.
		if detd, setd := e.elemOf(d.td), e.elemOf(s.td); detd != nil && setd != nil {
			dt, st := e.rtypeOf(detd), e.rtypeOf(setd)
			if dt.key != st.key {
				plain("reflect.Copy: %s != %s", dt.String(), st.String())
			}
		}
		ss = sv.Elems()
	case *runtime.TypedNil:
		// a nil slice source copies zero elements.
		ss = []runtime.Value{}
	case string:
		if et := e.elemOf(d.td); et != nil && e.kindOfTd(et) != reflect.Uint8 {
			trap("call of reflect.Copy on string Value")
		}
		for i := 0; i < len(sv); i++ {
			ss = append(ss, int64(sv[i]))
		}
	}
	if ss == nil {
		return nil, fmt.Errorf("reflect.Copy on non-slice")
	}
	n := len(ss)
	if len(ds.Elems()) < n {
		n = len(ds.Elems())
	}
	// each element is assigned by value — struct elements deep-copy.
	for i := 0; i < n; i++ {
		ds.SetElem(int64(i), runtime.Copy(ss[i]))
	}
	return int64(n), nil
}

// ---- arg helpers ----

func intOf(v runtime.Value) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case *runtime.Named:
		return intOf(x.V)
	case *runtime.GoValue:
		return intOf(x.V)
	case *runtime.UConst:
		// materialize at the constant's default type — Unwrap alone
		// yields the box, not an int64.
		if i, err := runtime.UConstNative(x); err == nil {
			if i64, ok := i.(int64); ok {
				return i64
			}
		}
	default:
		// a bound host scalar's payload is the host value itself when
		// the kinds line up (Tag keeps time.Duration(5) as a real
		// time.Duration), so read it by kind.
		rv := reflect.ValueOf(v)
		switch {
		case !rv.IsValid():
		case rv.CanInt():
			return rv.Int()
		case rv.CanUint():
			return int64(rv.Uint())
		}
	}
	return 0
}

func dirOf(v runtime.Value) (reflect.ChanDir, bool) {
	if gv, ok := v.(*runtime.GoValue); ok {
		if d, ok := gv.V.(reflect.ChanDir); ok {
			return d, true
		}
	}
	return reflect.BothDir, false
}
