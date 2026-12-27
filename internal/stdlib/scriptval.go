package stdlib

import (
	"go/ast"
	"reflect"
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// ScriptVal converts a Go-native result back to a runtime value. Concrete
// runtime types pass through; anything else (errors, host structs) is boxed
// as a GoValue — Value is `any`, so it cannot be a type-switch case itself.
func ScriptVal(v any) runtime.Value {
	switch x := v.(type) {
	case nil:
		return runtime.NIL
	case bool, string, float64:
		return x
	case int64:
		// int64 is a named type in Go — distinct from int at assert time —
		// so host int64 results ride in the box like the other sized ints.
		return NamedSized(x, x)
	case int:
		return int64(x)
	case int8, int16, int32:
		return NamedSized(x, reflect.ValueOf(x).Int())
	case uint, uint8, uint16, uint32, uint64, uintptr:
		// int64(x) keeps the full bit pattern — a >=2^63 uint64 like
		// math.Float64bits(-0.0) reinterprets losslessly.
		return NamedSized(x, int64(reflect.ValueOf(x).Uint()))
	case float32:
		// keep the declared width like a float32(x) conversion does —
		// equality and map keys need the float32 tag, the payload rides
		// in the float64 domain.
		return runtime.Tag(runtime.BasicTypedef("float32"), float64(x))
	case []byte:
		if x == nil {
			return &runtime.TypedNil{Typ: hostbridge.AnonSliceTyp("byte")}
		}
		// a []byte result keeps one byte per element; indexing still
		// vends the same byte-tagged values a literal would.
		return runtime.NewByteSlice(x, hostbridge.AnonSliceTyp("byte"))
	case []string:
		return StrsSlice(x)
	case []rune:
		return RuneSlice(x)
	case [][]byte:
		if x == nil {
			return &runtime.TypedNil{Typ: hostbridge.HostSliceTypOf(reflect.TypeFor[[]byte]())}
		}
		el := make([]runtime.Value, len(x))
		for i, b := range x {
			el[i] = ScriptVal(b)
		}
		return runtime.NewSlice(el, hostbridge.HostSliceTypOf(reflect.TypeFor[[]byte]()))
	case time.Duration:
		// durations stay raw host values: methods (.Hours(), .String())
		// dispatch through reflection and binaryOp unwraps for arithmetic.
		return x
	case []any:
		if x == nil {
			return &runtime.TypedNil{Typ: hostbridge.AnonSliceTyp("any")}
		}
		el := make([]runtime.Value, len(x))
		for i, e := range x {
			el[i] = ScriptVal(e)
		}
		return runtime.NewSlice(el, hostbridge.AnonSliceTyp("any"))
	case map[any]any:
		if x == nil {
			return &runtime.TypedNil{Typ: &runtime.TypeDef{Kind: runtime.KindMap,
				Anon: &ast.MapType{Key: ast.NewIdent("any"), Value: ast.NewIdent("any")}}}
		}
		m := runtime.NewMap(nil, true)
		for k, vv := range x {
			m.Insert(ScriptVal(k), ScriptVal(vv))
		}
		return m
	case runtime.Nil, *runtime.Tuple, *runtime.Cell, *runtime.Slice,
		*runtime.Map, *runtime.Struct, *runtime.Function, *runtime.Closure,
		*runtime.BoundMethod, *runtime.BuiltinFunc, *runtime.GoValue,
		*runtime.Chan, *runtime.TypeDef, *runtime.Iterator, *runtime.Package,
		*runtime.ImportRef, *runtime.Named, *runtime.TypedNil, *runtime.IfaceNil,
		*runtime.UConst, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return x
	default:
		// a nil *T of a named host type (os.Open's file on error), or a
		// nil chan/func of a predeclared spelling, is a typed nil, as
		// hostbridge.GoValueOf reads it: equal to nil, typed once stored in an
		// interface. A box would make `f == nil` false.
		if rv := reflect.ValueOf(x); (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Chan || rv.Kind() == reflect.Func || rv.Kind() == reflect.Slice || rv.Kind() == reflect.Map) && rv.IsNil() {
			if tn := hostbridge.HostNil(rv.Type()); tn != nil {
				return tn
			}
		}
		// an unnamed fixed-size host array (sha256.Sum256's [32]byte)
		// unboxes to a script array: the fixed-length typedef drives copy
		// semantics, comparability, and slicing.
		if rv := reflect.ValueOf(x); rv.Kind() == reflect.Array {
			return hostbridge.GoValueOf(rv)
		}
		return &runtime.GoValue{V: x}
	}
}
