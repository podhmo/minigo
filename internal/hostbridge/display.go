package hostbridge

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// Display returns a form of v to print with %v, as the print/println
// builtins spell it — nil takes print's spelling ((0x0,0x0) for a nil
// interface, [0/0]0x0 for a nil slice), and it never calls a script
// String or Error method. mc may be nil; a typed constant only
// materializes at its declared width when the caller can materialize.
//
// It follows pointers, and past maxDisplayDepth values deep, where v must be
// cyclic or is useless to read, it prints "...".
func Display(mc runtime.ConstMaterializer, v runtime.Value) any {
	return display(mc, v, maxDisplayDepth)
}

const maxDisplayDepth = 20

func display(mc runtime.ConstMaterializer, v runtime.Value, depth int) any {
	if depth == 0 {
		return "..."
	}
	switch x := v.(type) {
	case runtime.Nil, *runtime.IfaceNil:
		// print/println spell a nil interface like the runtime's
		// printeface: the (type,value) pair of nil pointers.
		return "(0x0,0x0)"
	case *runtime.TypedNil:
		// print/println spell a nil pointer-ish value like the runtime:
		// 0x0 for pointers/chans/maps/funcs, [0/0]0x0 for a nil slice.
		if x.Typ != nil {
			switch x.Typ.Kind {
			case runtime.KindSlice:
				return "[0/0]0x0"
			case runtime.KindPointer, runtime.KindChan, runtime.KindMap, runtime.KindFunc:
				return "0x0"
			}
		}
		return nil
	case *runtime.UConst:
		nv, err := runtime.UConstNative(x)
		if err != nil {
			return err.Error()
		}
		return display(mc, nv, depth-1)
	case *runtime.Named:
		// a typed constant materializes through its declared type, not
		// the default one: `uint64(1<<64 - 1)` is max-uint where the
		// untyped reading would overflow int.
		if mv, ok := ConstAtWidth(mc, x); ok {
			x = runtime.Tag(x.Typ, mv)
		}
		// a declared unsigned-int tag means the int64 payload holds
		// two's-complement bits: `var u uint = 18446744073709551615` and
		// `^uint64(0)` store -1 but print the unsigned reading.
		if iv, ok := x.V.(int64); ok {
			switch runtime.BasicNameOf(x.Typ) {
			case "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte":
				return uint64(iv)
			}
		}
		return display(mc, x.V, depth-1)
	case *runtime.Cell:
		return display(mc, x.Value(), depth-1)
	case *runtime.Slice:
		parts := make([]any, len(x.Elems()))
		for i, e := range x.Elems() {
			parts[i] = display(mc, e, depth-1)
		}
		return parts
	case *runtime.Tuple:
		// a multi-return value prints like Go's comma-separated values
		parts := make([]string, len(x.Elems))
		for i, e := range x.Elems {
			switch e.(type) {
			case runtime.Nil, *runtime.IfaceNil:
				parts[i] = "<nil>"
			default:
				parts[i] = fmt.Sprint(display(mc, e, depth-1))
			}
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case *runtime.Struct:
		parts := make([]any, len(x.Fields))
		for i, e := range x.Fields {
			parts[i] = display(mc, e, depth-1)
		}
		return fmt.Sprintf("{%v}", JoinDisplay(parts))
	case *runtime.Map:
		var sb strings.Builder
		sb.WriteString("map[")
		for i := 0; i < x.Len(); i++ {
			k, e := x.At(i)
			if i > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(fmt.Sprintf("%v:%v", display(mc, k, depth-1), display(mc, e, depth-1)))
		}
		sb.WriteByte(']')
		return sb.String()
	case *runtime.GoValue:
		// a host box prints its payload — complex128 as (9+10i),
		// not the wrapper's &{...} pointer spelling.
		return x.V
	default:
		return x
	}
}

// Printed returns what the print and println builtins print for v: like
// Display, but a pointer, slice, map, channel or function prints as its
// address, as the Go runtime does.
func Printed(mc runtime.ConstMaterializer, v runtime.Value) any {
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.Slice:
		addr, _ := runtime.AddrOf(x)
		return fmt.Sprintf("[%d/%d]%#x", x.Len(), x.Cap(), uintptr(addr))
	case *runtime.Struct:
		// only an interface value can hold one here
		return fmt.Sprintf("(%#x,%#x)", reflect.ValueOf(x.Def).Pointer(), reflect.ValueOf(x).Pointer())
	}
	if addr, ok := runtime.AddrOf(v); ok {
		return fmt.Sprintf("%#x", uintptr(addr))
	}
	x := Display(mc, v)
	switch rv := reflect.ValueOf(x); {
	case rv.CanInt(): // a time.Duration prints as a number
		return rv.Int()
	case rv.CanUint():
		return rv.Uint()
	}
	return x
}

// JoinDisplay joins printed parts with a single space, like println's
// separator.
func JoinDisplay(parts []any) string {
	var sb strings.Builder
	for i, p := range parts {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(fmt.Sprint(p))
	}
	return sb.String()
}

// CallOrPanic calls a script callback for its result, letting a script
// panic propagate as the panic it is (callback-in-builtin callers wrap
// when a panic must not cross the host boundary).
func CallOrPanic(v runtime.ScriptCaller, fn runtime.Value, args []runtime.Value) runtime.Value {
	r, err := v.Call(fn, args)
	if err != nil {
		panic(err)
	}
	return r
}

// CallBool runs a script predicate callback for its bool result.
func CallBool(vc runtime.ScriptCaller, fn runtime.Value, args ...runtime.Value) bool {
	b, _ := runtime.Unwrap(CallOrPanic(vc, fn, args)).(bool)
	return b
}

// HostStructValue is the struct a value of a bound struct type holds. Its
// box stores a *T so that scripts can set fields and call methods, but the
// value is a T: it prints without `&`, and the methods of *T are not in its
// method set. ok is false for a pointer and for a type whose box is a
// stand-in.
func HostStructValue(n *runtime.Named) (v any, ok bool) {
	if HostStructType(n) == nil {
		return nil, false
	}
	return reflect.ValueOf(n.V.(*runtime.GoValue).V).Elem().Interface(), true
}

// HostStructType is the type of [HostStructValue]'s result, or nil.
func HostStructType(n *runtime.Named) Type {
	gv, ok := n.V.(*runtime.GoValue)
	if !ok || n.Typ == nil || n.Typ.HostNew == nil && n.Typ.HostIdent == nil {
		return nil
	}
	rv := reflect.ValueOf(gv.V)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil
	}
	return BoxedStructType(n.Typ, rv.Type())
}

// BoxedStructType is the struct type T that td binds when values of td are
// boxed as box, a *T; nil for any other td.
func BoxedStructType(td *runtime.TypeDef, box Type) Type {
	if td.Spec != nil || td.Kind == runtime.KindPointer || box.Kind() != reflect.Pointer {
		return nil
	}
	t := box.Elem()
	if t.Kind() != reflect.Struct {
		return nil
	}
	// a stand-in goes by another name than the type it stands for
	switch t.String() {
	case td.Name, runtime.DisplayName(td):
		return t
	}
	if t.PkgPath()+"."+t.Name() == td.Name {
		return t
	}
	return nil
}
