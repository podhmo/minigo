// marshal.go converts script values to host values: the reflect.Value
// marshal for typed parameters (toReflectValueDepth), the eager `any`
// projection (deepHost and its HostMarshal state), the host-shape table
// that types slices/maps as real Go containers, and the struct twin
// packing for interpreted host structs.
//
// The VM-dependent pieces (constant materialization, callback/iface
// adaptation, the VM's intern tables) arrive through the Marshal hooks,
// wired once per process by the vm package.
package hostbridge

import (
	"fmt"
	"go/ast"
	"reflect"
	"sync"
	"unsafe"

	"github.com/podhmo/minigo/internal/runtime"
)

// PoolType is sync.Pool's reflect type — hostFieldValue keys Pool.New's
// opaque-result rule on it, and vm's composite literal path does too.
var PoolType = reflect.TypeFor[sync.Pool]()

// Marshal carries the VM hooks the host marshal needs. The vm package
// builds one per process; nil hooks disable the paths that need them.
type Marshal struct {
	// Materialize folds an untyped constant to its default type's value.
	Materialize func(u *runtime.UConst) (runtime.Value, error)
	// ConstArg converts a UConst at the target type without folding.
	ConstArg func(u *runtime.UConst, t reflect.Type) (rv reflect.Value, ok bool, err error)
	// AnchorCaller re-roots a callback caller on an idle anchor VM for
	// work outside Call (method selection, marshaling results).
	AnchorCaller func(vc runtime.VMCaller) runtime.VMCaller
	// AnchorMember is AnchorCaller for MemberCaller-shaped callers.
	AnchorMember func(vc runtime.MemberCaller) runtime.MemberCaller
	// HostErr returns the VM's script-error box for the caller, nil
	// when the caller carries no VM or the VM has no error binding —
	// the check must run before IfaceMember, which dereferences vc.
	HostErr func(vc runtime.CallerRef) func(runtime.MemberCaller, runtime.Value) error
	// HasVM reports whether vc reaches a live VM — a provisional nil
	// host shape must not cache when no VM can resolve the hooks.
	HasVM func(vc runtime.VMCaller) bool
	// ElemOf resolves a container typedef's element typedef.
	ElemOf func(vc runtime.VMCaller, td *runtime.TypeDef) (*runtime.TypeDef, error)
	// MapKeyOf resolves a map typedef's key typedef.
	MapKeyOf func(vc runtime.VMCaller, td *runtime.TypeDef) *runtime.TypeDef
	// AliasOf peels a `type A = B` typedef to B.
	AliasOf func(vc runtime.VMCaller, td *runtime.TypeDef) *runtime.TypeDef
	// HostTypOf returns the reflect type a bound typedef stands in.
	HostTypOf func(td *runtime.TypeDef) reflect.Type
	// ScriptBytes reads a script []byte's backing bytes in one pass.
	ScriptBytes func(x *runtime.Slice) ([]byte, bool)
	// FuncMapElem returns the elem converter when t is a registered
	// FuncMap (map[string]any) type, else nil.
	FuncMapElem func(t reflect.Type) func(runtime.Value, runtime.VMCaller) (reflect.Value, error)
	// TemplateCallableNout reports a script func's template-callable
	// result count (0 when it is not callable or not template-shaped).
	TemplateCallableNout func(m *runtime.Function) int
	// GoroutineID reports the running goroutine's id; it scopes the
	// call-projected container registry (callscope.go) so a host
	// callback arg crossing back resolves to the script value.
	GoroutineID func() int64
}

// NewWalk starts one marshal's walk/budget state.
func (m *Marshal) NewWalk() *HostMarshal {
	return m.newMarshal(runtime.NewWalk(), nil)
}

// maxHostConvertDepth caps the container/struct recursion a script
// value can drive into a host type: a cyclic twin (type T struct {
// next *T } with n.next = n) would otherwise recurse until the
// goroutine stack gives out — an uncatchable death, not a trap.
const maxHostConvertDepth = 128

// HostEvalBudget bounds the eager method calls one marshal may run.
// templateCallable methods are invoked at marshal time (see
// structDataHost), and a method returning a fresh object would expand
// that object's methods the same way, so without a cap a
// method-per-object chain never terminates — the earlier unbudgeted
// attempt hung on interpreted net/http structs.
const HostEvalBudget = 64

// A template run evaluates only the methods its templates name, so it may
// call many more of them: a program's help text reads a few members of
// every command and flag. The depth, methods on the results of methods, is
// what ends a chain of fresh objects.
const (
	templateEvalBudget = 10000
	templateEvalDepth  = 32
)

var ErrorType = reflect.TypeFor[error]()

// HostBasicTypes maps the predeclared basic type names to their Go types.
var HostBasicTypes = map[string]reflect.Type{
	"bool": reflect.TypeFor[bool](), "string": reflect.TypeFor[string](),
	"int": reflect.TypeFor[int](), "int8": reflect.TypeFor[int8](), "int16": reflect.TypeFor[int16](),
	"int32": reflect.TypeFor[int32](), "int64": reflect.TypeFor[int64](), "rune": reflect.TypeFor[rune](),
	"uint": reflect.TypeFor[uint](), "uint8": reflect.TypeFor[uint8](), "uint16": reflect.TypeFor[uint16](),
	"uint32": reflect.TypeFor[uint32](), "uint64": reflect.TypeFor[uint64](), "byte": reflect.TypeFor[byte](),
	"uintptr": reflect.TypeFor[uintptr](), "float32": reflect.TypeFor[float32](), "float64": reflect.TypeFor[float64](),
	"complex64": reflect.TypeFor[complex64](), "complex128": reflect.TypeFor[complex128](),
}

// OpaqueContainers are host container types whose `any` method args are
// pure storage: the callee never reflects over the value, it hands it
// back on a later load (Pool.Get, Map.Load, atomicBox.Load,
// context.Value) or compares it against another boxed arg
// (Map.CompareAndSwap). A script value
// crosses these boundaries verbatim inside the `any` box, exactly as
// gc's interface boxing keeps it — marshaling to a host projection
// would invoke the value's niladic methods on every Store (a json
// Decoder's ReadToken/SkipValue on every Put), calls gc never makes. Keyed by
// reflect.Type's string so *stdatomic.AtomicBox — the bound
// sync/atomic.Value/Pointer cell (it lives in internal/stdlib/atomic now) — can join; vm
// cannot name it without an import cycle.
var OpaqueContainers = map[string]bool{
	"*sync.Pool":           true,
	"*sync.Map":            true,
	"*context.valueCtx":    true,
	"*stdatomic.AtomicBox": true,
	// Engine.Call's variadic args are pass-through embedding inputs,
	// not data the callee reflects over. Projecting them would run
	// niladic methods (httptest.ResponseRecorder.Result) before the
	// nested engine ever starts the call.
	"*minigo.Engine": true,
}

var stringAnyMapType = reflect.TypeFor[map[string]any]()

// hostMarshal carries the state one deepHost walk shares: walk folds
// cyclic values back to the projection already built for them — a host
// map or slice may legally contain itself — and budget caps the eager
// template-method calls described above.
type HostMarshal struct {
	// M resolves the VM-side hooks (materialize, adapt, intern tables).
	M      *Marshal
	Walk   *runtime.Walk
	Budget int
	// filling marks struct projections currently being built, so a cyclic
	// reference does not look like a completed projection to refresh.
	filling map[runtime.Value]bool
	// names limits the methods evaluated during a template run.
	names *memberNames
	// depth counts the enclosing method results being converted.
	depth int
}

// newMarshal is the state of one conversion for a call whose
// templates spell names, nil for a call that runs no template.
func (m *Marshal) newMarshal(w *runtime.Walk, names *memberNames) *HostMarshal {
	h := &HostMarshal{M: m, Walk: w, Budget: HostEvalBudget, names: names}
	if names != nil {
		h.Budget = templateEvalBudget
	}
	return h
}

// ConversionError marks a script/host marshalling failure. The VM maps
// it to runtime.TrapCodeHostConversion while preserving the causal error
// for errors.As/Unwrap.
type ConversionError struct{ Err error }

func (e *ConversionError) Error() string { return e.Err.Error() }
func (e *ConversionError) Unwrap() error { return e.Err }

func conversionResult(rv reflect.Value, err error) (reflect.Value, error) {
	if err != nil {
		return rv, &ConversionError{Err: err}
	}
	return rv, nil
}

// toReflectValue marshals a runtime value to a reflect.Value of the
// requested type: empty interfaces carry the value verbatim (a *Cell stays
// a pointer, slices/maps cross unconverted), func types wrap the callable
// so the host can invoke it back on the calling VM (vc), named/cell
// wrappers unwrap, slices and maps convert element-wise, scalars assign or
// convert.
func (m *Marshal) ToReflect(v runtime.Value, t reflect.Type, vc runtime.VMCaller) (reflect.Value, error) {
	return conversionResult(m.toReflectValueDepth(v, t, vc, 0))
}

func (m *Marshal) toReflectValueDepth(v runtime.Value, t reflect.Type, vc runtime.VMCaller, depth int) (reflect.Value, error) {
	if depth > maxHostConvertDepth {
		return reflect.Value{}, fmt.Errorf("cannot convert to %s: value nesting too deep", t)
	}
	if u, ok := v.(*runtime.UConst); ok {
		if rv, ok, err := m.ConstArg(u, t); ok {
			return rv, err
		}
		mv, err := m.Materialize(u)
		if err != nil {
			return reflect.Value{}, err
		}
		v = mv
	}
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		if v == nil || v == runtime.NIL {
			return reflect.Zero(t), nil
		}
		// a host func taking `any` can only consume the value through
		// reflect, so script containers marshal to real host values —
		// slices as []any, maps as map[any]any. Pointer-like values stay
		// verbatim: their address-ness is the point. callReflectFunc
		// copies a converted slice's elements back after the call.
		v = m.DeepHost(v, vc, m.scopedWalk())
		if v == nil || v == runtime.NIL {
			return reflect.Zero(t), nil
		}
		av := reflect.ValueOf(v)
		if !av.IsValid() {
			return reflect.Zero(t), nil
		}
		out := reflect.New(t).Elem()
		out.Set(av)
		return out, nil
	}
	if t.Kind() == reflect.Func {
		return m.adaptFunc(v, t, vc)
	}
	// holder keeps the pointer-like node (Cell/FieldRef/IndexRef) the
	// final value was loaded through: when the parameter wants a pointer
	// the callee can write through, a fresh host pointer is built here
	// and callReflectFunc copies the pointee back into holder.
	// orig keeps the arg as passed — a `&w` cell, a field ref — so the
	// interface adaptation below sees the arg's method set under Go's
	// receiver rule (a pointer's set includes pointer receivers).
	// namedTyp keeps the outermost named tag the unwrap peels: a script
	// struct reached through `type P pattern` is typed P, not pattern,
	// so the source-twin conversion below must not claim it for
	// pattern's host type. Unnamed typedefs (a *T wrapper) name nothing,
	// so only a named tag counts.
	var holder runtime.Value
	var namedTyp *runtime.TypeDef
	orig := v
	for {
		if n, ok := v.(*runtime.Named); ok {
			if t.Kind() == reflect.Interface {
				if s, rt, ok := SliceViewOf(n); ok && rt.Implements(t) {
					// sort.IntSlice(xs) for a sort.Interface parameter
					return m.toReflectValueDepth(s, rt, vc, depth+1)
				}
				if holder == nil {
					if sv, ok := hostStructFor(n, t); ok {
						return sv, nil
					}
				}
			}
			if namedTyp == nil && n.Typ != nil && n.Typ.Name != "" {
				namedTyp = n.Typ
			}
			v = n.V
			continue
		}
		switch x := v.(type) {
		case *runtime.UConst:
			// a typed constant keeps its constant-domain payload under
			// the type tag — time.Duration(5) is Named{time.Duration,
			// UConst} — so it converts at the parameter's type the same
			// way a bare untyped constant does above.
			if rv, ok, err := m.ConstArg(x, t); ok {
				return rv, err
			}
			mv, err := m.Materialize(x)
			if err != nil {
				return reflect.Value{}, err
			}
			v = mv
			continue
		case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef:
			holder = v // last ref wins — the deepest pointer chain link
		}
		if _, isGV := v.(*runtime.GoValue); isGV {
			// a host value is the peel's terminal — the GoValue case
			// below reads its box; dereferencing a *T box would mint
			// an endless chain of pointee boxes.
			break
		}
		if dv, ok := runtime.Deref(v); ok {
			v = dv
			continue
		}
		break
	}
	var av reflect.Value
	switch x := v.(type) {
	case nil, runtime.Nil:
		return reflect.Zero(t), nil
	case *runtime.TypedNil, *runtime.IfaceNil:
		if t == ErrorType && runtime.NilDeclaredTyp(orig) != nil {
			// `var e *E; error(e)` is a non-nil error carrying a
			// typed nil — boxing it as zero drops the cause (gc's
			// context.Cause returns the (*E)(nil), not Canceled).
			if he := m.HostErr(vc); he != nil {
				if err := he(vc, orig); err != nil {
					return reflect.ValueOf(&err).Elem(), nil
				}
			}
		}
		return reflect.Zero(t), nil
	case *runtime.GoValue:
		av = reflect.ValueOf(x.V)
	case *runtime.Slice:
		if t.Kind() != reflect.Slice && t.Kind() != reflect.Array {
			return reflect.Value{}, fmt.Errorf("cannot convert script slice to %s", t)
		}
		// an unboxed host slice marshals back as its own backing —
		// `buf.Bytes()` handed to a FuncMap func shares the buffer, so
		// the callee's element writes reach it like gc's would.
		if x.Host.IsValid() && x.Host.Type().AssignableTo(t) {
			av = x.Host
			break
		}
		out := reflect.New(t).Elem()
		// byte slices marshal in one pass — the element loop below
		// builds a reflect.Value per byte otherwise (issue #362).
		if t.Elem().Kind() == reflect.Uint8 {
			if bs, ok := m.ScriptBytes(x); ok {
				if t.Kind() == reflect.Slice {
					av = reflect.ValueOf(bs)
				} else {
					reflect.Copy(out, reflect.ValueOf(bs))
					av = out
				}
				break
			}
		}
		if t.Kind() == reflect.Slice {
			out.Set(reflect.MakeSlice(t, len(x.Elems()), len(x.Elems())))
		}
		for i, e := range x.Elems() {
			if i >= out.Len() {
				break
			}
			ev, err := m.toReflectValueDepth(e, t.Elem(), vc, depth+1)
			if err != nil {
				return reflect.Value{}, err
			}
			out.Index(i).Set(ev)
		}
		av = out
	case *runtime.Map:
		if t.Kind() != reflect.Map {
			return reflect.Value{}, fmt.Errorf("cannot convert script map to %s", t)
		}
		out := reflect.MakeMapWithSize(t, x.Len())
		for i := 0; i < x.Len(); i++ {
			k, e := x.At(i)
			kv, err := m.toReflectValueDepth(k, t.Key(), vc, depth+1)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("map key: %w", err)
			}
			var ev reflect.Value
			if fme := m.FuncMapElem(t); fme != nil {
				ev, err = fme(e, vc)
			} else {
				ev, err = m.toReflectValueDepth(e, t.Elem(), vc, depth+1)
			}
			if err != nil {
				return reflect.Value{}, fmt.Errorf("map elem: %w", err)
			}
			out.SetMapIndex(kv, ev)
		}
		av = out
	case *runtime.Struct:
		// a source twin of a host struct type — an interpreted
		// net/http.pattern for the real net/http.pattern — packs into a
		// fresh host struct field-by-field, so interpreted stdlib writes
		// like `r.pat = pat` land real values host code reads back
		// (Request.PathValue). The fresh struct is a snapshot, not an
		// alias: mutating the script value later does not reach the
		// stamped copy. A value tagged by a different named type — a
		// `type P pattern` conversion — is not a twin either, matching
		// gc's named-type unassignability; and a look-alike of another
		// package stays unconvertible, like gc's type error.
		var hst reflect.Type
		if t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
			hst = t.Elem()
		} else if t.Kind() == reflect.Struct {
			hst = t
		}
		hostNamedIs := HostNamedIs
		if tw, ok := vc.(runtime.HostNamedTwinner); ok {
			hostNamedIs = tw.HostNamedTwin
		}
		if hst == nil || !hostNamedIs(hst, x.Def) || (namedTyp != nil && namedTyp != x.Def) {
			av = reflect.ValueOf(x)
			break
		}
		pv := reflect.New(hst)
		if err := m.fillHostStruct(pv.Elem(), x, vc, depth); err != nil {
			return reflect.Value{}, err
		}
		if t.Kind() == reflect.Pointer {
			av = pv
		} else {
			av = pv.Elem()
		}
	case string, bool, int64, float64:
		av = reflect.ValueOf(x)
	default:
		av = reflect.ValueOf(x)
	}
	if !av.IsValid() {
		return reflect.Zero(t), nil
	}
	if av.Type().AssignableTo(t) {
		return av, nil
	}
	// a host facade unwraps to the value its API type names — a
	// *scriptFile fills a *os.File slot (cmd.ExtraFiles) with the file
	// it wraps.
	if gv, isGV := v.(*runtime.GoValue); isGV {
		if uw, ok := gv.V.(interface{ UnwrapHost() any }); ok {
			if uav := reflect.ValueOf(uw.UnwrapHost()); uav.IsValid() && uav.Type().AssignableTo(t) {
				return uav, nil
			}
		}
	}
	// a host-typed composite literal boxes `*T`; placing it inside a
	// `T` field/element (e.g. []unicode.Range16{{...}}) needs the pointee.
	if av.Kind() == reflect.Pointer && !av.IsNil() && av.Type().Elem().AssignableTo(t) {
		return av.Elem(), nil
	}
	if av.Type().ConvertibleTo(t) {
		return av.Convert(t), nil
	}
	// `&b` / pointer-var args cross as the pointee value — rebuild a real
	// host pointer when the parameter wants one (a *T param or an
	// interface the pointer type implements, like io.Writer). The temp
	// points at a copy; callReflectFunc writes it back to holder.
	if holder != nil {
		if t.Kind() == reflect.Pointer && av.Type().ConvertibleTo(t.Elem()) {
			pv := reflect.New(t.Elem())
			pv.Elem().Set(av.Convert(t.Elem()))
			return pv, nil
		}
		if pt := reflect.PointerTo(av.Type()); pt.AssignableTo(t) {
			pv := reflect.New(av.Type())
			pv.Elem().Set(av)
			return pv, nil
		}
	}
	// a script value that declares the interface's methods adapts to a
	// live proxy: host code calling back into script — bufio.Reset on an
	// interpreted chunkWriter, or io.Copy fed an interpreted body — can
	// reach the script methods through it.
	if t.Kind() == reflect.Interface && t.NumMethod() > 0 {
		if t == ErrorType {
			// a script error crossing into a host `error` slot (a
			// CancelCauseFunc's cause) boxes like every other script
			// error the host sees, so errors.Is/== agree on it.
			if he := m.HostErr(vc); he != nil {
				if _, ok := runtime.IfaceMember(vc, orig, "Error"); ok {
					if err := he(vc, orig); err != nil {
						return reflect.ValueOf(&err).Elem(), nil
					}
				}
			}
		}
		if pv, ok := m.adaptIface(orig, t, vc); ok {
			return pv, nil
		}
	}
	return reflect.Value{}, fmt.Errorf("cannot use %s as %s", av.Type(), t)
}

// deepHost converts a script value for an `any` parameter: containers
// become real host values (Slice → []any, Map → map[any]any) so the
// callee can reflect over them; Named and GoValue unwrap; typed nils
// read as nil (a nil slice or map as its typed zero, see hostNilOf);
// structs marshal to fabricated *struct{...} values (see
// structDataHost).
// Everything else — funcs, non-struct pointers — stays verbatim.
func (m *Marshal) DeepHost(v runtime.Value, vc runtime.VMCaller, h *HostMarshal) runtime.Value {
	switch x := v.(type) {
	case nil, runtime.Nil:
		return nil
	case *runtime.TypedNil:
		if p, ok := h.names.nilPointer(x.Typ, vc); ok {
			return p
		}
		return m.hostNilOf(x.Typ, vc)
	case *runtime.IfaceNil:
		// `var a any = s` with a nil s []string: the same typed zero
		// (coerce turns the TypedNil into a concretely tagged IfaceNil).
		if p, ok := h.names.nilPointer(x.Typ, vc); ok {
			return p
		}
		return m.hostNilOf(x.Typ, vc)
	case *runtime.UConst:
		mv, err := m.Materialize(x)
		if err != nil {
			panic(&runtime.Panic{Value: &runtime.GoValue{V: err}})
		}
		return m.DeepHost(mv, vc, h)
	case *runtime.Named:
		// a named func value keeps its tag across the boundary: `any`
		// storage (sync.Map and friends) must hand back the same
		// interface value, so `Decompressor(f)` stored and loaded
		// still asserts to zip.Decompressor — an unnamed func value
		// would not. Other payloads marshal through like before.
		switch x.V.(type) {
		case *runtime.Function, *runtime.Closure,
			*runtime.BoundMethod, *runtime.BuiltinFunc:
			// an iter.Seq / iter.Seq2 crosses as a real host seq func,
			// so a host ranging over it (text/template's {{range}})
			// can drive it through reflect.
			if hf, ok := m.hostSeqFunc(x, vc); ok {
				return hf
			}
			return v
		}
		// a bound host scalar (time.Duration, time.Month) crosses as
		// the host type — its int64 or constant payload alone would
		// reach the callee as a bare int64, losing String and %T.
		if x.Typ != nil && x.Typ.HostScalar != nil {
			if hv, ok := runtime.HostScalarOf(x.Typ, x.V); ok {
				return hv
			}
		}
		// a sized basic (int8, float32, rune) or a script type defined
		// over one (`type N int8`) crosses at that basic Go type — the
		// payload alone is the widened int64/float64 the VM computes in.
		// A script type's own name has no host equivalent.
		if hv, ok := h.templateScalar(x, vc); ok {
			return hv
		}
		if s, rt, ok := SliceViewOf(x); ok {
			// the projection registers by its data pointer, which the
			// conversion to the named type keeps
			if hv := reflect.ValueOf(m.DeepHost(s, vc, h)); hv.IsValid() && hv.Type().ConvertibleTo(rt) {
				return hv.Convert(rt).Interface()
			}
		}
		if rt := HostBasicTypes[runtime.BasicNameOf(x.Typ)]; rt != nil && x.Typ.HostNew == nil {
			if rv, ok := convertBasic(m.DeepHost(x.V, vc, h), rt); ok {
				return rv.Interface()
			}
		}
		return m.DeepHost(x.V, vc, h)
	case int64:
		// a bare int64 is a script `int` (sized ints carry a tag)
		return int(x)
	case *runtime.GoValue:
		return x.V
	case *runtime.Struct:
		return structDataHost(x, x, vc, h)
	case *runtime.Slice, *runtime.Map:
		if old, ok := h.Walk.Seen(v); ok {
			m.refreshProjectedContainer(v, old, vc)
			return old
		}
		if sv, ok := v.(*runtime.Slice); ok && sv.Host.IsValid() && sv.Host.Len() == len(sv.Elems()) {
			// an unboxed host slice crosses back as its own backing —
			// `buf.Bytes()` in a FuncMap arg shares the buffer, so the
			// callee's element writes reach it like gc's would.
			out := sv.Host.Interface()
			m.registerProjected(v, out)
			return out
		}
		if out, ok := h.typedContainer(v, vc); ok {
			m.registerProjected(v, out)
			return out
		}
		out, _ := h.Walk.Container(v, func(e runtime.Value) any {
			return m.DeepHost(e, vc, h)
		}, projectionInterfaceKey)
		m.registerProjected(v, out)
		return out
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		// a script pointer to a struct can't offer the host its
		// address — only data — so it marshals like the struct value,
		// except the pointer keeps its wider method set (pointer
		// receivers) exactly as Go's *T does.
		if dv, ok := runtime.Deref(x); ok {
			if s, ok := dv.(*runtime.Struct); ok {
				return structDataHost(x, s, vc, h)
			}
			if h.names != nil && h.depth < maxHostConvertDepth {
				return h.templatePointer(v, dv, vc)
			}
		}
		return v
	}
	return v
}

// templatePointer is what a template gets for p, a pointer to dv: a host
// pointer, which it follows to print, range over, index or measure dv. A
// pointer with methods stays as it is, so that printing finds them.
func (h *HostMarshal) templatePointer(p, dv runtime.Value, vc runtime.VMCaller) any {
	if set, unsure := vc.MethodSetOf(p); len(set) > 0 || unsure {
		return p
	}
	h.depth++
	defer func() { h.depth-- }()
	hv := reflect.ValueOf(h.M.DeepHost(dv, vc, h))
	if !hv.IsValid() {
		return p
	}
	out := reflect.New(hv.Type())
	out.Elem().Set(hv)
	return out.Interface()
}

// hostNilOf is the host value a nil slice or map of type td crosses an
// `any` as: its typed zero, as in Go, where a nil []Pt in an interface is
// not a nil interface — a nil []string field reaches text/template's
// {{join .Tags}} as a []string, and {{len .Users}} counts a nil []Pt as 0.
// A type with a host shape ([hostShapeOf]) keeps it; any other falls back
// to the generic projection's []any / map[any]any, the shape a non-nil
// value of the same type takes. Every other nil reads as a bare nil.
func (m *Marshal) hostNilOf(td *runtime.TypeDef, vc runtime.VMCaller) any {
	if td == nil {
		return nil
	}
	if rt := HostNilType(td); rt != nil {
		// a nil named host map or slice (a request's Form, net.IP)
		return reflect.Zero(rt).Interface()
	}
	if td2 := m.AliasOf(vc, td); td2 != nil {
		td = td2
	}
	switch td.Kind {
	case runtime.KindSlice:
		if at, ok := td.Anon.(*ast.ArrayType); ok && at.Len != nil {
			return nil // an array has no nil
		}
		if rt := m.cachedHostShape(vc, td); rt != nil {
			return reflect.Zero(rt).Interface()
		}
		return []any(nil)
	case runtime.KindMap:
		if rt := m.cachedHostShape(vc, td); rt != nil {
			return reflect.Zero(rt).Interface()
		}
		return map[any]any(nil)
	}
	return nil
}

// typedContainer marshals a script slice, array or map whose type has a
// host shape ([hostShapeOf]) into a real Go value of that type —
// []int, [2]string, map[string]int — so the callee sees the same type gc
// would pass. ok is false when there is no shape or an element does not
// fit it; the caller then falls back to the generic []any / map[any]any.
// An `any`-element container registers before marshaling, so cycles fold back.
func (h *HostMarshal) typedContainer(v runtime.Value, vc runtime.VMCaller) (any, bool) {
	var td *runtime.TypeDef
	switch x := v.(type) {
	case *runtime.Slice:
		if x.Virtual() {
			return nil, false
		}
		td = x.Typ
	case *runtime.Map:
		td = x.Typ
	}
	rt := h.scalarShape(v, h.M.cachedHostShape(vc, td), vc)
	if rt == nil {
		return nil, false
	}
	switch x := v.(type) {
	case *runtime.Slice:
		switch rt.Kind() {
		case reflect.Slice:
			if bs, ok := x.Bytes(); ok && rt.Elem().Kind() == reflect.Uint8 {
				out := reflect.MakeSlice(rt, len(bs), len(bs))
				reflect.Copy(out, reflect.ValueOf(bs))
				h.Walk.Register(x, out.Interface())
				return out.Interface(), true
			}
			if out, ok := basicSliceFill(rt, x.Elems()); ok {
				h.Walk.Register(x, out)
				return out, true
			}
			out := reflect.MakeSlice(rt, len(x.Elems()), len(x.Elems()))
			if rt.Elem().Kind() == reflect.Interface {
				// only an `any` element can lead back to this slice, and
				// an `any` slot accepts every element: no fallback later.
				h.Walk.Register(x, out.Interface())
			}
			for i, e := range x.Elems() {
				if !h.setHost(out.Index(i), e, vc) {
					return nil, false
				}
			}
			h.Walk.Register(x, out.Interface())
			return out.Interface(), true
		case reflect.Array:
			if rt.Len() != len(x.Elems()) {
				return nil, false
			}
			out := reflect.New(rt).Elem()
			for i, e := range x.Elems() {
				if !h.setHost(out.Index(i), e, vc) {
					return nil, false
				}
			}
			return out.Interface(), true
		}
	case *runtime.Map:
		if rt.Kind() != reflect.Map {
			return nil, false
		}
		if rt == stringAnyMapType {
			if out, ok := h.stringAnyMap(x, vc); ok {
				return out, true
			}
		}
		ifaceKey := rt.Key().Kind() == reflect.Interface
		// keys convert first: a key that does not fit makes the whole
		// map fall back before anything registers with the walk.
		keys := make([]reflect.Value, x.Len())
		for i := range keys {
			k, _ := x.At(i)
			kv := reflect.New(rt.Key()).Elem()
			if ifaceKey {
				if uk := projectionInterfaceKey(k); uk != nil {
					kv.Set(reflect.ValueOf(uk))
				}
			} else if !h.setHost(kv, k, vc) {
				return nil, false
			}
			keys[i] = kv
		}
		out := reflect.MakeMapWithSize(rt, x.Len())
		if rt.Elem().Kind() == reflect.Interface {
			h.Walk.Register(x, out.Interface())
		}
		ev := reflect.New(rt.Elem()).Elem()
		for i, kv := range keys {
			_, e := x.At(i)
			ev.SetZero()
			if !h.setHost(ev, e, vc) {
				// only a concrete element can fail, and then nothing
				// registered this map
				return nil, false
			}
			out.SetMapIndex(kv, ev)
		}
		h.Walk.Register(x, out.Interface())
		return out.Interface(), true
	}
	return nil, false
}

// stringAnyMap fills a native map[string]any — the common template data
// shape — with no reflect call per entry. ok is false (and nothing is
// registered) when a key is not a plain script string.
func (h *HostMarshal) stringAnyMap(x *runtime.Map, vc runtime.VMCaller) (map[string]any, bool) {
	n := x.Len()
	for i := 0; i < n; i++ {
		k, _ := x.At(i)
		if _, ok := k.(string); !ok {
			return nil, false
		}
	}
	out := make(map[string]any, n)
	h.Walk.Register(x, out)
	for i := 0; i < n; i++ {
		k, e := x.At(i)
		out[k.(string)] = h.M.DeepHost(e, vc, h)
	}
	return out, true
}

// basicSliceFill builds the common basic slices ([]int, []string,
// []float64, []bool) natively when every element is a raw script scalar
// — no reflect call per element. ok is false for any other shape.
func basicSliceFill(rt reflect.Type, elems []runtime.Value) (any, bool) {
	switch rt {
	case reflect.TypeFor[[]int]():
		out := make([]int, len(elems))
		for i, e := range elems {
			n, ok := e.(int64)
			if !ok {
				return nil, false
			}
			out[i] = int(n)
		}
		return out, true
	case reflect.TypeFor[[]string]():
		out := make([]string, len(elems))
		for i, e := range elems {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	case reflect.TypeFor[[]float64]():
		out := make([]float64, len(elems))
		for i, e := range elems {
			f, ok := e.(float64)
			if !ok {
				return nil, false
			}
			out[i] = f
		}
		return out, true
	case reflect.TypeFor[[]bool]():
		out := make([]bool, len(elems))
		for i, e := range elems {
			b, ok := e.(bool)
			if !ok {
				return nil, false
			}
			out[i] = b
		}
		return out, true
	}
	return nil, false
}

// hostStructFor copies the host struct value n holds for a slot of
// interface type t. The variable's box is a *T, but the value's dynamic
// type is T: `color.Palette{color.RGBA{...}}` holds a color.RGBA that
// later writes to the variable do not reach. ok is false when n is not
// such a value or only *T has t's methods.
func hostStructFor(n *runtime.Named, t reflect.Type) (reflect.Value, bool) {
	if !runtime.HostStructTagged(n) {
		return reflect.Value{}, false
	}
	gv, ok := n.V.(*runtime.GoValue)
	if !ok {
		return reflect.Value{}, false
	}
	pv := reflect.ValueOf(gv.V)
	if pv.Kind() != reflect.Pointer || pv.IsNil() || pv.Type().Elem().Kind() != reflect.Struct || !pv.Type().Elem().Implements(t) {
		return reflect.Value{}, false
	}
	sv := reflect.New(pv.Type().Elem()).Elem()
	sv.Set(pv.Elem())
	return sv, true
}

// setHost stores script value e into dst, a slot of a typed host
// container: raw script scalars store straight into a basic slot (no
// boxing), anything else marshals through deepHost and converts within
// its basic class. ok is false when the value does not fit the slot.
func (h *HostMarshal) setHost(dst reflect.Value, e runtime.Value, vc runtime.VMCaller) bool {
	raw := e
	if n, ok := e.(*runtime.Named); ok && dst.Kind() != reflect.Interface {
		// a tagged scalar (int8, `type U8 uint8`, time.Month) stores its
		// payload into a concrete slot directly; the slot's type is the
		// host shape of the tag.
		raw = n.V
	}
	switch ev := raw.(type) {
	case int64:
		switch k := dst.Kind(); {
		case k >= reflect.Int && k <= reflect.Int64:
			dst.SetInt(ev)
			return true
		case k >= reflect.Uint && k <= reflect.Uintptr:
			dst.SetUint(uint64(ev))
			return true
		}
	case float64:
		if k := dst.Kind(); k == reflect.Float32 || k == reflect.Float64 {
			dst.SetFloat(ev)
			return true
		}
	case string:
		if dst.Kind() == reflect.String {
			dst.SetString(ev)
			return true
		}
	case bool:
		if dst.Kind() == reflect.Bool {
			dst.SetBool(ev)
			return true
		}
	}
	hv := h.M.DeepHost(e, vc, h)
	if dst.Kind() == reflect.Interface {
		if hv != nil {
			dst.Set(reflect.ValueOf(hv))
		}
		return true
	}
	cv, ok := convertBasic(hv, dst.Type())
	if !ok {
		rv := reflect.ValueOf(hv)
		if !rv.IsValid() || !rv.Type().AssignableTo(dst.Type()) {
			return false
		}
		cv = rv
	}
	dst.Set(cv)
	return true
}

// hostFieldValue converts x for a host struct field: toReflectValue,
// except that a script sync.Pool.New keeps its result opaque — the
// pool hands it back through Get, which returns a script value verbatim
// (GoValueOf), so it must not marshal: a struct would become a
// *struct{...} projection, invoking its niladic methods on every miss,
// and a named non-struct would lose its script type (the same rule as
// Pool.Put).
func (m *Marshal) HostFieldValue(x runtime.Value, owner reflect.Type, name string, ft reflect.Type, vc runtime.VMCaller) (reflect.Value, error) {
	if owner == PoolType && name == "New" && ft.Kind() == reflect.Func {
		switch x.(type) {
		case *runtime.Function, *runtime.Closure, *runtime.BoundMethod:
			if vc != nil {
				return m.adaptFuncOut(x, ft, vc, true)
			}
		}
	}
	return m.ToReflect(x, ft, vc)
}

// fillHostStruct copies a script struct's fields into the host struct
// out, name by name. The script type is the host type's source twin —
// [HostNamedIs] gates the conversion at the call site — so the
// field names line up; a field the host lacks is skipped (toolchain
// skew adds or drops internals). Unexported fields set through their
// address: out is freshly allocated, so the write stays private to the
// twin being built.
func (m *Marshal) fillHostStruct(out reflect.Value, s *runtime.Struct, vc runtime.VMCaller, depth int) error {
	st := out.Type()
	for i, name := range s.Def.Fields {
		fv := out.FieldByName(name)
		if !fv.IsValid() {
			continue
		}
		ev, err := m.toReflectValueDepth(s.Fields[i], fv.Type(), vc, depth+1)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", st, name, err)
		}
		if fv.CanSet() {
			fv.Set(ev)
			continue
		}
		if !fv.CanAddr() {
			return fmt.Errorf("%s.%s: field is not writable", st, name)
		}
		reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem().Set(ev)
	}
	return nil
}

// nilishHost reports whether v reads as nil to a host — the same cases
// DeepHost collapses.
func nilishHost(v runtime.Value) bool {
	switch v.(type) {
	case nil, runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		return true
	}
	return false
}
