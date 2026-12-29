package builtin

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/version"
	"io"
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/internal/vm"
)

// appendElemSize reports the element byte size and pointerfulness gc's
// growslice uses for the new cap — a script []byte's elements are 1
// byte even though the host backing slot is 16. A slice whose element
// typedef cannot be resolved falls back to the slot size.
func appendElemSize(v runtime.VMCaller, rtyp *runtime.TypeDef, elemTyp func() *runtime.TypeDef) (uintptr, bool) {
	var etd *runtime.TypeDef
	if rtyp != nil {
		if e, err := v.ElemOf(rtyp); err == nil {
			etd = e
		}
	}
	if etd == nil {
		etd = elemTyp()
	}
	if etd == nil {
		return 16, false
	}
	if l := minireflect.LayoutOf(minireflect.CallerHooks(v), etd); l.Size > 0 {
		return l.Size, !l.Pointers
	}
	return 16, false
}

// hostEnv is the engine surface builtins may observe: the //go:embed
// path/type surface plus the configured output writer.
type hostEnv interface {
	source.EmbedEnv
	Out() io.Writer
	// MainLang is the language version of the main module, "" for none.
	MainLang() string
}

func mainLang(ee hostEnv) string {
	if ee == nil {
		return ""
	}
	return ee.MainLang()
}

func engineOutput(ee hostEnv) func() io.Writer {
	return func() io.Writer {
		if ee != nil {
			if w := ee.Out(); w != nil {
				return w
			}
		}
		return io.Discard
	}
}

// printBuiltin matches gc's operand concatenation: print(1, 2) writes
// "12" with no separator at all.
func printBuiltin(out func() io.Writer) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		w := runtime.WriterForTask(out(), runtime.CallerTask(v))
		for _, a := range args {
			fmt.Fprint(w, hostbridge.Printed(materializerOf(v), a))
		}
		return runtime.NIL, nil
	}
}

// printlnBuiltin matches gc's operand spacing: println always spaces its
// operands and terminates the line.
func printlnBuiltin(out func() io.Writer) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		parts := make([]any, len(args))
		for i, a := range args {
			parts[i] = hostbridge.Printed(materializerOf(v), a)
		}
		fmt.Fprintln(runtime.WriterForTask(out(), runtime.CallerTask(v)), parts...)
		return runtime.NIL, nil
	}
}

// Env returns the predeclared universe: builtin functions and builtin
// type names (as *TypeDef values so `int(x)` is a normal conversion
// call). ee resolves the go:embed builtin's paths and print/println's
// output (the engine supplies its binding env).
func Env(ee hostEnv) *runtime.Env {
	env := runtime.NewEnv()

	bf := func(name string, fn func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error)) {
		env.Set(name, &runtime.BuiltinFunc{Name: name, Fn: fn})
	}
	bfLeaf := func(name string, fn func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error)) {
		env.Set(name, &runtime.BuiltinFunc{Name: name, Fn: fn, Leaf: true})
	}

	bfLeaf("len", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		x := args[0]
		if c, ok := x.(*runtime.Cell); ok {
			x = c.Value()
		}
		if n, ok := nilArrLen(v, x); ok {
			return n, nil
		}
		return lenOf(x)
	})
	bfLeaf("cap", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		x := args[0]
		if c, ok := x.(*runtime.Cell); ok {
			x = c.Value()
		}
		if n, ok := nilArrLen(v, x); ok {
			return n, nil
		}
		return capOf(x)
	})
	env.Set("append", &runtime.BuiltinFunc{Name: "append", Forwards: true, Leaf: true, Fn: appendFn})
	bfLeaf("copy", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		sliceOf := func(x runtime.Value) (*runtime.Slice, bool) {
			switch s := x.(type) {
			case *runtime.Named:
				if ss, ok := s.V.(*runtime.Slice); ok {
					return ss, true
				}
			case *runtime.Slice:
				return s, true
			case *runtime.Cell:
				if ss, ok := s.Value().(*runtime.Slice); ok {
					return ss, true
				}
			case *runtime.TypedNil, *runtime.IfaceNil, runtime.Nil:
				return nil, true // nil slice: copies 0 elements
			}
			// a boxed host slice (net.IP) reads as a snapshot
			if sv, ok := vm.UnboxHostSlice(x); ok {
				ss, _ := sv.(*runtime.Slice)
				return ss, true
			}
			return nil, false
		}
		_, _, hostDst := vm.HostSliceOf(args[0])
		var dst *runtime.Slice
		ok1 := hostDst
		if !hostDst {
			dst, ok1 = sliceOf(args[0])
		}
		src, ok2 := sliceOf(args[1])
		if src == nil && ok1 {
			// copy(dst, "str"): a string source copies into []byte. A
			// declared untyped const arrives as a *UConst — materialize
			// it like the literal Go folds at compile time.
			if s, ok := hostbridge.ConstNative(runtime.Unwrap(args[1])).(string); ok {
				var typ *runtime.TypeDef
				if dst != nil {
					// a nil-slice dst copies 0 elements — keep Typ
					// propagation only when there is a real dst.
					typ = dst.Typ
				}
				src = runtime.NewByteSlice([]byte(s), typ)
				ok2 = true
			}
		}
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("copy on non-slice")
		}
		if hostDst {
			// copy into a boxed host slice writes its backing; src is
			// a snapshot of its own, so overlapping host slices copy
			// like memmove.
			var el []runtime.Value
			if src != nil {
				el = src.Elems()
				if src.Virtual() {
					el = slices.Repeat([]runtime.Value{src.ZeroValue()}, int(src.Len()))
				}
			}
			return copyIntoHostSlice(v, args[0], el)
		}
		if dst == nil || src == nil {
			return int64(0), nil
		}
		// the counts are LOGICAL: a virtual zero-size slice's elements
		// were never materialized into Elems — N carries the length.
		dstLen := dst.Len()
		srcLen := src.Len()
		n := dstLen
		if srcLen < n {
			n = srcLen
		}
		if dst.Virtual() {
			// writes into a virtual slice are unobservable: a copied
			// element is the type's single zero-size value either way.
			return int64(n), nil
		}
		if src.Virtual() {
			// a virtual source vends its shared zero-size element — the
			// fill is bounded by the real destination's length.
			for i := int64(0); i < n; i++ {
				dst.SetElem(i, v.Copy(src.ZeroValue()))
			}
			return int64(n), nil
		}
		db, dstBytes := dst.Bytes()
		sb, srcBytes := src.Bytes()
		if dstBytes || srcBytes {
			switch {
			case dstBytes && srcBytes:
				return int64(copy(db[:n], sb[:n])), nil
			case dstBytes:
				tmp := make([]byte, n)
				for i := int64(0); i < n; i++ {
					b, ok := runtime.ByteOf(src.Elem(i))
					if !ok {
						return nil, fmt.Errorf("copy element %d is not a byte", i)
					}
					tmp[i] = b
				}
				return int64(copy(db[:n], tmp)), nil
			default:
				for i := int64(0); i < n; i++ {
					dst.SetElem(i, runtime.ByteValue(sb[i]))
				}
				return int64(n), nil
			}
		}
		// copy through a snapshot: dst and src may overlap in the same
		// backing array (e.g. copy(s[2:], s[1:]) shifting a queue), and a
		// forward element loop would cascade-write the source.
		tmp := make([]runtime.Value, n)
		for i := int64(0); i < n; i++ {
			tmp[i] = v.Copy(src.Elems()[i])
		}
		for i := int64(0); i < n; i++ {
			dst.SetElem(i, tmp[i])
		}
		return int64(n), nil
	})
	bfLeaf("delete", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		// The key operand takes the same declared-key-type coercion an
		// index expression does — map[float64]int{1:7} deletes by
		// float64(1), and a mismatched key traps like gc's compile
		// reject rather than silently keeping the element.
		kvFor := func(mapTd *runtime.TypeDef) (runtime.Value, error) {
			kv := v.MapKeyOperand(mapTd, args[1])
			if u, ok := kv.(*runtime.UConst); ok {
				// no declared key type to materialize against — keep the
				// raw native shape (complex keys box into GoValue).
				nv, err := runtime.UConstNative(u)
				if err != nil {
					return nil, err
				}
				if cv, isC := nv.(complex128); isC {
					nv = &runtime.GoValue{V: cv}
				}
				kv = nv
			}
			return kv, nil
		}
		check := func(mapTd *runtime.TypeDef) (runtime.Value, error) {
			_, err := kvFor(mapTd)
			return runtime.NIL, err
		}
		drop := func(m *runtime.Map) (runtime.Value, error) {
			kv, err := kvFor(m.Typ)
			if err != nil {
				return nil, err
			}
			m.Delete(kv)
			return runtime.NIL, nil
		}
		switch m := args[0].(type) {
		case *runtime.Named:
			if mm, ok := m.V.(*runtime.Map); ok {
				return drop(mm)
			}
			return nil, fmt.Errorf("delete on named %s", m.Typ.Name)
		case *runtime.Map:
			return drop(m)
		case *runtime.Cell:
			if mm, ok := m.Value().(*runtime.Map); ok {
				return drop(mm)
			}
			return nil, fmt.Errorf("delete on %T", args[0])
		case *runtime.TypedNil:
			// delete on a nil map is a no-op — the key still runs the
			// static declared-key-type check.
			return check(m.Typ)
		case *runtime.IfaceNil:
			return check(m.Typ)
		case runtime.Nil:
			// delete on a nil map is a no-op
		case *runtime.GoValue:
			// a boxed host named map (url.Values, http.Header)
			if hd, ok := v.(runtime.HostMapDeleter); ok && hd.HostMapDelete(m, args[1]) {
				return runtime.NIL, nil
			}
			return nil, fmt.Errorf("delete on %T", args[0])
		default:
			return nil, fmt.Errorf("delete on %T", args[0])
		}
		return runtime.NIL, nil
	})
	bfLeaf("make", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		td, ok := args[0].(*runtime.TypeDef)
		if !ok {
			return nil, fmt.Errorf("make of non-type %T", args[0])
		}
		// `type Header = textproto.MIMEHeader`, or `type T M`
		var defined *runtime.TypeDef
		for range 8 {
			if td.Kind == runtime.KindNamedBasic && td.HostNew == nil && defined == nil {
				defined = td
			} else if td.Kind != runtime.KindAlias && td.Kind != runtime.KindNamedBasic || td.HostNew != nil {
				break
			}
			t, err := v.ResolveType(td, runtime.TypeExpr(td))
			if err != nil {
				return nil, err
			}
			if t == nil || t == td {
				break
			}
			td = t
		}
		if defined != nil {
			args = append([]runtime.Value{td}, args[1:]...)
			r, err := makeOf(v, td, args)
			if err != nil {
				return nil, err
			}
			return runtime.TagShared(defined, r), nil
		}
		return makeOf(v, td, args)
	})
	bf(compile.EmbedBuiltin, func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		return source.EmbedBuiltin(ee, compile.EmbedBuiltin, v, args)
	})
	bfLeaf("new", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("new expects exactly one argument")
		}
		if td, ok := args[0].(*runtime.TypeDef); ok {
			return &runtime.Cell{Elem: v.Zero(td), Typ: td}, nil
		}
		// Go 1.26: new(expr) allocates and initializes to a copy of the
		// expression's value — the cell is typed by the value's own
		// typedef rather than a declared type form.
		if _, isNil := args[0].(runtime.Nil); isNil {
			return nil, fmt.Errorf("cannot use nil as type or value in new")
		}
		return &runtime.Cell{Elem: v.Copy(args[0]), Typ: v.TypeOf(args[0])}, nil
	})
	bfLeaf("close", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		var ch *runtime.Chan
		switch x := args[0].(type) {
		case *runtime.Chan:
			ch = x
		case *runtime.Named:
			ch, _ = x.V.(*runtime.Chan)
		case *runtime.Cell:
			ch, _ = x.Value().(*runtime.Chan)
		case *runtime.TypedNil, *runtime.IfaceNil, runtime.Nil:
			panic(runtime.CloseNilChanPanic())
		default:
			return nil, fmt.Errorf("close of non-channel %T", args[0])
		}
		if ch == nil || ch.C == nil {
			panic(runtime.CloseNilChanPanic())
		}
		// a second close — or a send past close — panics via the host
		// channel itself, which the VM surfaces as a script panic
		close(ch.C)
		return runtime.NIL, nil
	})
	bf("panic", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		// panic(nil) carries a *PanicNilError since Go 1.21 — recover()
		// reports a non-nil value.
		// In a main module that is older it is a nil one (GODEBUG
		// panicnil=1 is that module's default).
		arg := args[0]
		nilPanic := func() *runtime.Panic {
			if lang := mainLang(ee); lang != "" && version.Compare("go"+lang, "go1.21") < 0 {
				return &runtime.Panic{Value: runtime.NIL}
			}
			return &runtime.Panic{Value: &runtime.PanicNilError{}}
		}
		switch a := runtime.Unwrap(arg).(type) {
		case runtime.Nil:
			panic(nilPanic())
		case *runtime.IfaceNil:
			// the nil interface itself panics as nil; a typed nil
			// already boxed in an interface stays a non-nil payload.
			if runtime.IsNilIface(a) {
				panic(nilPanic())
			}
		case *runtime.TypedNil:
			// a typed nil crosses panic's any parameter boxed into an
			// interface — recover() hands back a non-nil value carrying
			// the nil pointer's dynamic type.
			arg = &runtime.IfaceNil{Typ: a.Typ}
		}
		// VC lets Error() render a script payload's Error()/String()
		// text — `panic(err)` prints like gc's, not a value dump.
		// a deferred store to the variable must not reach the payload.
		panic(&runtime.Panic{Value: runtime.Copy(arg), VC: v})
	})
	bf("recover", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		return v.Recover(), nil
	})
	bfLeaf("complex", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("complex expects two arguments")
		}
		if c, ok := complexConst(args[0], args[1]); ok {
			return c, nil
		}
		re, ok1 := ArgFloat(args[0])
		im, ok2 := ArgFloat(args[1])
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("complex on non-numeric")
		}
		// float32 operands yield a complex64 (the narrower side wins —
		// Go types the call by its arguments' type, not float64).
		if namedFloat32(args[0]) || namedFloat32(args[1]) {
			return &runtime.GoValue{V: complex64(complex(re, im))}, nil
		}
		return &runtime.GoValue{V: complex(re, im)}, nil
	})
	bfLeaf("real", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		// a constant stays a constant: real(1+2i) is the untyped
		// float 1, still materializable to any numeric target.
		if r, ok := constPart(args[0], false); ok {
			return r, nil
		}
		cv, w, ok := argComplex(args[0])
		if !ok {
			return nil, fmt.Errorf("real of %T", args[0])
		}
		if w == 64 {
			return runtime.Tag(runtime.BasicTypedef("float32"), float64(real(complex64(cv)))), nil
		}
		return real(cv), nil
	})
	bfLeaf("imag", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if r, ok := constPart(args[0], true); ok {
			return r, nil
		}
		cv, w, ok := argComplex(args[0])
		if !ok {
			return nil, fmt.Errorf("imag of %T", args[0])
		}
		if w == 64 {
			return runtime.Tag(runtime.BasicTypedef("float32"), float64(imag(complex64(cv)))), nil
		}
		return imag(cv), nil
	})
	bfLeaf("min", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		return minMax(v, "min", args, false)
	})
	bfLeaf("max", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		return minMax(v, "max", args, true)
	})
	bfLeaf("clear", func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		switch m := runtime.Unwrap(args[0]).(type) {
		case *runtime.Map:
			m.Clear()
		case *runtime.Slice:
			clearSlice(v, m)
		case *runtime.TypedNil, *runtime.IfaceNil, runtime.Nil:
			// clear of a nil map or slice is a no-op
		case *runtime.GoValue:
			// a boxed host named map or slice
			if hc, ok := v.(runtime.HostClearer); !ok || !hc.HostClear(m) {
				return nil, fmt.Errorf("clear of %T", args[0])
			}
		default:
			return nil, fmt.Errorf("clear of %T", args[0])
		}
		return runtime.NIL, nil
	})
	// print/println write to the engine's configured output, like
	// fmt.Print* does.
	out := engineOutput(ee)
	bf("print", printBuiltin(out))
	bf("println", printlnBuiltin(out))

	// builtin type names
	for _, n := range []string{
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "complex64", "complex128",
		"string", "bool", "byte", "rune",
	} {
		env.Set(n, runtime.BasicTypedef(n))
	}
	// any / error: predeclared interface typedefs (assertion + decl targets)
	env.Set("any", &runtime.TypeDef{Name: "any", Kind: runtime.KindInterface})
	// error carries its requirement as a real interface AST so the
	// facade's signature machinery (ifaceSigsOf → methodSet) can check
	// Implements/TypeAssert against `Error() string` rather than
	// degenerating to the empty interface.
	env.Set("error", &runtime.TypeDef{
		Name:  "error",
		Kind:  runtime.KindInterface,
		MReqs: []string{"Error"},
		Anon: &ast.InterfaceType{Methods: &ast.FieldList{List: []*ast.Field{{
			Names: []*ast.Ident{{Name: "Error"}},
			Type: &ast.FuncType{
				Params:  &ast.FieldList{},
				Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("string")}}},
			},
		}}}},
	})
	return env
}

// nilArrLen folds len/cap of a nil *[N]T to its constant N — Go's len
// of an array-typed operand never evaluates the operand.
func nilArrLen(v runtime.ArraySizer, x runtime.Value) (runtime.Value, bool) {
	if n, ok := x.(*runtime.Named); ok {
		x = n.V
	}
	tn, ok := x.(*runtime.TypedNil)
	if !ok || tn.Typ == nil || tn.Typ.Kind != runtime.KindPointer {
		return nil, false
	}
	at := runtime.PtrArrayType(tn.Typ)
	if at == nil {
		return nil, false
	}
	if n, ok := v.ArrayLenOf(&runtime.TypeDef{Anon: at, Pkg: tn.Typ.Pkg, File: tn.Typ.File}); ok {
		return n, true
	}
	return nil, false
}

func lenOf(v runtime.Value) (runtime.Value, error) {
	switch x := v.(type) {
	case *runtime.Named:
		return lenOf(x.V)
	case *runtime.UConst:
		// len("lit")/len(NamedConstStr) — Go folds the call on a
		// constant operand; materialize before measuring.
		nv, err := runtime.UConstNative(x)
		if err != nil {
			return nil, err
		}
		return lenOf(nv)
	case *runtime.Slice:
		return x.Len(), nil // N for a virtual zero-size-element slice
	case *runtime.Map:
		return int64(x.Len()), nil
	case *runtime.Chan:
		return int64(len(x.C)), nil
	case string:
		return int64(len(x)), nil
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		return int64(0), nil // len(nil slice/map/chan) == 0
	case *runtime.GoValue:
		// a boxed host named slice or map (net.IP, http.Header) keeps
		// its box for method dispatch; measure the host value itself.
		switch rv := reflect.ValueOf(x.V); rv.Kind() {
		case reflect.Chan:
			if isTimeChan(rv) {
				return int64(0), nil
			}
			return int64(rv.Len()), nil
		case reflect.Slice, reflect.Array, reflect.Map, reflect.String:
			return int64(rv.Len()), nil
		}
		return nil, fmt.Errorf("len of %T", v)
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		// a pointer to an array
		if dv, ok := runtime.Deref(x); ok {
			if a, ok := runtime.Unwrap(dv).(*runtime.Slice); ok && runtime.ArrayTypedef(a.Typ) {
				return a.Len(), nil
			}
		}
		return nil, fmt.Errorf("len of %T", v)
	default:
		return nil, fmt.Errorf("len of %T", v)
	}
}

// isTimeChan reports whether rv, a host channel, carries time.Time: the
// channel of a time.Timer/Ticker/After, which minigo serves through a
// 1-buffered feed proxy (newChanFeed). Since Go 1.23 timer channels are
// synchronous, so len and cap report 0 rather than the proxy's buffer.
// A script chan time.Time is a runtime.Chan and never reaches here.
func isTimeChan(rv reflect.Value) bool {
	return rv.Type().Elem() == reflect.TypeFor[time.Time]()
}

func capOf(v runtime.Value) (runtime.Value, error) {
	switch x := v.(type) {
	case *runtime.Named:
		return capOf(x.V)
	case *runtime.Cell:
		return capOf(x.Value())
	case *runtime.Slice:
		return x.Cap(), nil // CapN for a virtual zero-size-element slice
	case *runtime.Chan:
		return int64(cap(x.C)), nil
	case *runtime.GoValue:
		switch rv := reflect.ValueOf(x.V); rv.Kind() {
		case reflect.Chan:
			if isTimeChan(rv) {
				return int64(0), nil
			}
			return int64(rv.Cap()), nil
		case reflect.Slice, reflect.Array:
			return int64(rv.Cap()), nil
		}
		return lenOf(v)
	default:
		return lenOf(v)
	}
}

// minMax implements the builtins min and max. Go types the call like an
// operator chain: untyped constant operands convert to the type of the
// typed operand (`max(200, u8)` is the uint8 200, `min(m, 1)` an M),
// a non-constant shift `1<<n` truncates at that type, and an all-
// constant call is an untyped constant of the widest kind among its
// operands (`min(1, 2.5)` is the float constant 1).
func minMax(v runtime.ConvertTyper, name string, args []runtime.Value, isMax bool) (runtime.Value, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%s needs at least one argument", name)
	}
	args, err := unifyMinMaxArgs(v, args)
	if err != nil {
		return nil, err
	}
	// Any NaN operand makes the result NaN wherever it sits — the
	// orderedLess fold alone cannot see it since NaN is never less.
	for _, a := range args {
		if isFloatNaN(a) {
			return a, nil
		}
	}
	m := args[0]
	for _, a := range args[1:] {
		if isMax && orderedLess(m, a) || !isMax && orderedLess(a, m) {
			m = a
		}
	}
	if u, ok := m.(*runtime.UConst); ok && !u.Wrap {
		m = widenConstKind(u, args)
	}
	return m, nil
}

// unifyMinMaxArgs converts min/max's untyped constant operands to the
// type of the first typed operand. With no typed operand, non-constant
// shift values (Wrap) settle at int, their default type; constants
// stay untyped. A host named basic (fs.FileMode from a host call) keeps
// its constants as they are — they compare by payload.
func unifyMinMaxArgs(v runtime.ConvertTyper, args []runtime.Value) ([]runtime.Value, error) {
	var typed runtime.Value
	hasConst := false
	for _, a := range args {
		if _, ok := a.(*runtime.UConst); ok {
			hasConst = true
		} else if typed == nil {
			typed = a
		}
	}
	if !hasConst {
		return args, nil
	}
	var td *runtime.TypeDef
	switch {
	case typed != nil:
		// a host named scalar rides either boxed (*GoValue) or raw —
		// `3 * time.Second` stores a bare stdtime.Duration as the
		// runtime value, so probe both shapes.
		_, rt, host := runtime.HostNamedScalar(typed)
		if !host {
			_, rt, host = runtime.HostNamedPayload(typed)
		}
		if host {
			// a host named basic (fs.FileMode from os.Stat): its
			// constants become host values of that type.
			out := make([]runtime.Value, len(args))
			for i, a := range args {
				out[i] = a
				if u, ok := a.(*runtime.UConst); ok {
					hv, err := hostNamedConst(rt, u)
					if err != nil {
						return nil, err
					}
					out[i] = hv
				}
			}
			return out, nil
		}
		td = v.TypeOf(typed)
		if td == nil {
			return args, nil
		}
	default:
		td = runtime.BasicTypedef("int")
	}
	out := make([]runtime.Value, len(args))
	for i, a := range args {
		out[i] = a
		u, ok := a.(*runtime.UConst)
		if !ok || (typed == nil && !u.Wrap) {
			continue
		}
		cv, err := v.Convert(td, u)
		if err != nil {
			return nil, err
		}
		out[i] = cv
	}
	return out, nil
}

// hostNamedConst converts an untyped constant to a value of the host
// named basic type rt (an integer, string or bool kind), truncating a
// non-constant shift value (Wrap) to rt's width.
func hostNamedConst(rt reflect.Type, u *runtime.UConst) (runtime.Value, error) {
	rv := reflect.New(rt).Elem()
	cv := u.V
	switch rt.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if cv.Kind() == constant.Float {
			cv = constant.ToInt(cv)
		}
		if cv.Kind() != constant.Int {
			return nil, fmt.Errorf("cannot use constant %s as %s", u.V, rt)
		}
		w := runtime.WrapInt64(cv)
		if u.Wrap && len(u.WrapOps) > 0 {
			var wok bool
			if w, wok = runtime.WrapReplayAtKind(u, rt.Kind()); !wok {
				return nil, fmt.Errorf("constant %s: integer divide by zero", u.V)
			}
		}
		if rv.CanInt() {
			rv.SetInt(w)
			if !u.Wrap && (rv.Int() != w || constant.Compare(cv, token.NEQ, constant.MakeInt64(w))) {
				return nil, fmt.Errorf("constant %s overflows %s", u.V, rt)
			}
		} else {
			rv.SetUint(uint64(w))
			if !u.Wrap && (constant.Sign(cv) < 0 || rv.Uint() != uint64(w)) {
				return nil, fmt.Errorf("constant %s overflows %s", u.V, rt)
			}
		}
	case reflect.String:
		if cv.Kind() != constant.String {
			return nil, fmt.Errorf("cannot use constant %s as %s", u.V, rt)
		}
		rv.SetString(constant.StringVal(cv))
	case reflect.Bool:
		if cv.Kind() != constant.Bool {
			return nil, fmt.Errorf("cannot use constant %s as %s", u.V, rt)
		}
		rv.SetBool(constant.BoolVal(cv))
	default:
		return u, nil
	}
	return &runtime.GoValue{V: rv.Interface()}, nil
}

// widenConstKind gives an all-constant min/max result the widest kind
// among the operands — Go's untyped constant expression rule: `min(1,
// 2.5)` is the float constant 1, `max(1, 'a')` a rune constant.
func widenConstKind(u *runtime.UConst, args []runtime.Value) *runtime.UConst {
	kind, isRune := u.V.Kind(), u.Rune
	for _, a := range args {
		au, ok := a.(*runtime.UConst)
		if !ok {
			return u
		}
		if k := au.V.Kind(); k > kind && k <= constant.Complex {
			kind = k
		}
		isRune = isRune || au.Rune
	}
	switch {
	case kind == u.V.Kind() && isRune == u.Rune:
		return u
	case kind == constant.Float:
		return &runtime.UConst{V: constant.ToFloat(u.V)}
	case kind == constant.Complex:
		return &runtime.UConst{V: constant.ToComplex(u.V)}
	case kind == constant.Int:
		return &runtime.UConst{V: u.V, Rune: isRune}
	}
	return u
}

// hostNamedPayloads reads two min/max operands of the same host named
// basic type — a host fs.FileMode from os.Stat and the source io/fs's
// fs.ModeSymlink, or two host values — as their underlying payloads.
// ok is false when either side is not such a value or the types differ.
func hostNamedPayloads(a, b runtime.Value) (runtime.Value, runtime.Value, bool) {
	pa, ra, aHost := hostScalarOf(a)
	pb, rb, bHost := hostScalarOf(b)
	switch {
	case aHost && bHost:
		return pa, pb, ra == rb
	case aHost:
		if n, ok := b.(*runtime.Named); ok && hostbridge.HostTwinOf(ra, n.Typ) {
			return pa, OrderScalar(n.V), true
		}
	case bHost:
		if n, ok := a.(*runtime.Named); ok && hostbridge.HostTwinOf(rb, n.Typ) {
			return OrderScalar(n.V), pb, true
		}
	}
	return nil, nil, false
}

// hostScalarOf reads a host named basic — boxed (GoValue) or the raw
// host scalar a bound package's constant or method result carries
// (time.Month from Time.Month) — as its payload and host type.
func hostScalarOf(x runtime.Value) (runtime.Value, reflect.Type, bool) {
	switch x.(type) {
	case *runtime.GoValue:
		return runtime.HostNamedScalar(x)
	case *runtime.Named, *runtime.UConst, int64, float64, string, bool:
		return nil, nil, false
	}
	return runtime.HostNamedPayload(x)
}

// isFloatNaN reports whether x is a NaN float — Named-peeled, since a
// declared float type propagates NaN the same way.
func isFloatNaN(x runtime.Value) bool {
	if n, ok := x.(*runtime.Named); ok {
		x = n.V
	}
	if _, ok := x.(*runtime.UConst); ok {
		return false // constants have no NaN — materializing an oversized one panics
	}
	switch f := hostbridge.ConstNative(runtime.Unwrap(x)).(type) {
	case float64:
		return math.IsNaN(f)
	case float32:
		return math.IsNaN(float64(f))
	}
	return false
}

// values: ints, floats and strings compare naturally; a float NaN is
// never less. Named values compare by their underlying.
func orderedLess(a, b runtime.Value) bool {
	if pa, pb, ok := hostNamedPayloads(a, b); ok {
		a, b = pa, pb
	}
	if ua, ub, ok := unsignedPair(a, b); ok {
		return ua < ub
	}
	if ca, ok := a.(*runtime.UConst); ok && !ca.Wrap && numericConst(ca) {
		if cb, ok := b.(*runtime.UConst); ok && !cb.Wrap && numericConst(cb) {
			// two untyped constants compare exactly: one may be past
			// int's range, as in `uint64(max(1<<63, 5))`.
			return constant.Compare(ca.V, token.LSS, cb.V)
		}
	}
	a = runtime.Unwrap(a)
	b = runtime.Unwrap(b)
	// const operands compare by their default-type value — min/max
	// of constants is itself a constant expression in Go, so the
	// winning (still-UConst) argument is what gets returned.
	a = hostbridge.ConstNative(a)
	b = hostbridge.ConstNative(b)
	// a raw host integer scalar (time.Duration) compares by its int64
	// nanoseconds — the same reading the VM's equality path uses.
	if iv, ok := runtime.SmallIntOf(a); ok {
		a = iv
	}
	if iv, ok := runtime.SmallIntOf(b); ok {
		b = iv
	}
	switch x := a.(type) {
	case int64:
		switch y := b.(type) {
		case int64:
			return x < y
		case float64:
			return float64(x) < y
		}
	case float64:
		switch y := b.(type) {
		case int64:
			return x < float64(y)
		case float64:
			return x < y
		}
	case string:
		if y, ok := b.(string); ok {
			return x < y
		}
	}
	return false
}

// unsignedPair reads two operands of an unsigned integer type as uint64.
// A tagged unsigned value carries its bits in an int64, so one past
// MaxInt64 reads negative without its type; a boxed uint64 is the same
// value outside the int64 range. ok is false when neither operand is
// unsigned, or one is not an integer.
func unsignedPair(a, b runtime.Value) (ua, ub uint64, ok bool) {
	if !unsignedOperand(a) && !unsignedOperand(b) {
		return 0, 0, false
	}
	ua, aok := uintPayload(a)
	ub, bok := uintPayload(b)
	return ua, ub, aok && bok
}

// uintPayload reads x's integer payload as uint64, a typed constant's
// (`uint64(1<<63)`) in the exact domain.
func uintPayload(x runtime.Value) (uint64, bool) {
	x = runtime.Unwrap(x)
	if u, ok := x.(*runtime.UConst); ok {
		if u.Wrap {
			n, ok := runtime.WrapReplay(u, nil)
			return uint64(n), ok && n >= 0
		}
		cv := constant.ToInt(u.V)
		if cv.Kind() != constant.Int || constant.Sign(cv) < 0 {
			return 0, false
		}
		return constant.Uint64Val(cv)
	}
	return hostbridge.UintOperand(x)
}

// unsignedOperand reports whether x is a value of an unsigned integer
// type: a tag over one, or a boxed host unsigned.
func unsignedOperand(x runtime.Value) bool {
	switch t := x.(type) {
	case *runtime.Named:
		return UnsignedName(runtime.BasicNameOf(t.Typ))
	case *runtime.GoValue:
		_, ok := hostbridge.HostUint(t.V)
		return ok
	}
	return false
}

// UnsignedName reports whether a basic type's name is an unsigned
// integer width, whose int64 payloads mean unsigned bits.
func UnsignedName(name string) bool {
	switch name {
	case "uint", "uint8", "byte", "uint16", "uint32", "uint64", "uintptr":
		return true
	}
	return false
}

// constNative materializes an untyped constant reaching a builtin
// argument — the call Go would fold at compile time runs at runtime
// constPart implements real/imag on a constant operand: an untyped
// complex constant gives an untyped FLOAT constant (`real(1+2i)/2` is
// 0.5), a typed one — `complex64(c)`, Tag{complex64, UConst} — the
// constant at the matching float type (float32 for complex64).
func constPart(x runtime.Value, imagPart bool) (runtime.Value, bool) {
	var tag *runtime.TypeDef
	if n, ok := x.(*runtime.Named); ok {
		tag, x = n.Typ, n.V
	}
	u, ok := x.(*runtime.UConst)
	if !ok || !numericConst(u) || u.Wrap {
		return nil, false
	}
	part := constant.Real(u.V)
	if imagPart {
		part = constant.Imag(u.V)
	}
	r := &runtime.UConst{V: constant.ToFloat(part)}
	if tag == nil {
		return r, true
	}
	switch runtime.BasicNameOf(tag) {
	case "complex64":
		f32, _ := constant.Float32Val(r.V)
		return runtime.Tag(runtime.BasicTypedef("float32"), &runtime.UConst{V: constant.MakeFloat64(float64(f32))}), true
	case "complex128":
		return runtime.Tag(runtime.BasicTypedef("float64"), r), true
	}
	return nil, false
}

// complexConst folds complex(re, im) over two untyped constants into
// the untyped complex constant Go makes of it (`const k = complex(3,
// 0)` still converts to int).
func complexConst(re, im runtime.Value) (runtime.Value, bool) {
	ur, ok1 := re.(*runtime.UConst)
	ui, ok2 := im.(*runtime.UConst)
	if !ok1 || !ok2 || ur.Wrap || ui.Wrap {
		return nil, false
	}
	rv, iv := constant.ToFloat(ur.V), constant.ToFloat(ui.V)
	if rv.Kind() != constant.Float || iv.Kind() != constant.Float {
		return nil, false
	}
	return &runtime.UConst{V: constant.BinaryOp(rv, token.ADD, constant.MakeImag(iv))}, true
}

// argFloat reads a builtin argument as float64 (ints promote).
func ArgFloat(x runtime.Value) (float64, bool) {
	switch n := runtime.Unwrap(x).(type) {
	case *runtime.UConst:
		// a constant under a typedef tag stays a constant:
		// `float32(1.5)` is Tag{float32, UConst}, still numeric.
		if n.V.Kind() == constant.Complex {
			if constant.Sign(constant.Imag(n.V)) != 0 {
				return 0, false
			}
			f, _ := constant.Float64Val(constant.ToFloat(constant.Real(n.V)))
			return runtime.CanonConstZero(f), true
		}
		if n.V.Kind() != constant.Int && n.V.Kind() != constant.Float {
			return 0, false
		}
		f, _ := constant.Float64Val(n.V)
		return runtime.CanonConstZero(f), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// argComplex reads a builtin argument as complex128 with its width —
// ints and floats promote to complex128.
func argComplex(x runtime.Value) (complex128, int, bool) {
	w := 128
	if n, ok := x.(*runtime.Named); ok {
		if runtime.BasicNameOf(n.Typ) == "complex64" {
			w = 64
		}
		x = n.V
	}
	switch n := x.(type) {
	case *runtime.UConst:
		// a typed complex constant (`complex64(c)`) keeps its exact
		// parts; read both halves.
		if n.V.Kind() == constant.Complex {
			re, _ := constant.Float64Val(constant.ToFloat(constant.Real(n.V)))
			im, _ := constant.Float64Val(constant.ToFloat(constant.Imag(n.V)))
			return complex(re, im), w, true
		}
	case *runtime.GoValue:
		switch c := n.V.(type) {
		case complex64:
			return complex128(c), 64, true
		case complex128:
			return c, 128, true
		}
	}
	if f, ok := ArgFloat(x); ok {
		return complex(f, 0), 128, true
	}
	return 0, 0, false
}

// numericConst reports whether a constant is numeric — real/imag on a
// non-complex-kind constant is Go's compile-time reject.
func numericConst(u *runtime.UConst) bool {
	switch u.V.Kind() {
	case constant.Int, constant.Float, constant.Complex:
		return true
	}
	return false
}

// namedFloat32 reports whether x carries a float32 typedef.
func namedFloat32(x runtime.Value) bool {
	n, ok := x.(*runtime.Named)
	return ok && hostbridge.Float32Tag(n.Typ)
}

// Format returns a form of v to print with %v, such as an [Engine.Run]
// result, without running script code. Unlike repl.REPL.Display it does
// not call String or Error methods, and nil values take the print
// builtin's spelling: (0x0,0x0) for a nil interface, [0/0]0x0 for a nil
// slice.
// materializerOf views a builtin caller as the optional constant
// materialization capability display needs. CallerRef: the caller is
// only probed for the capability, never invoked.
func materializerOf(v runtime.CallerRef) runtime.ConstMaterializer {
	mc, _ := v.(runtime.ConstMaterializer)
	return mc
}

func Format(v runtime.Value) any {
	return hostbridge.Display(nil, v)
}

func clearSlice(v runtime.VMCaller, m *runtime.Slice) {
	if bs, ok := m.Bytes(); ok {
		clear(bs)
		if m.Host.IsValid() {
			m.CommitHost()
		}
		return
	}
	if m.Virtual() {
		return
	}
	zero := v.ElemZero(m.Typ)
	et, err := v.ElemOf(m.Typ)
	if err != nil {
		et = nil
	}
	w, _ := v.(runtime.SlotOverwriter)
	for i := int64(0); i < m.Len(); i++ {
		// each slot has an array of its own, which stays.
		if w == nil || !w.OverwriteSlot(et, m.Elem(i), zero) {
			m.SetElem(i, runtime.Copy(zero))
		}
	}
}

// makeOf is make for the slice, map or channel type td. args are the
// arguments of the call.
func makeOf(v runtime.VMCaller, td *runtime.TypeDef, args []runtime.Value) (runtime.Value, error) {
	if r, ok := hostbridge.MakeHostType(td, args); ok {
		return r, nil // a bound host slice or map type (net.IP)
	}
	switch td.Kind {
	case runtime.KindSlice:
		n := int64(0)
		if len(args) > 1 {
			n = hostbridge.Int64Of(runtime.Unwrap(args[1]))
		}
		cap := n
		if len(args) > 2 {
			cap = hostbridge.Int64Of(runtime.Unwrap(args[2]))
		}
		zero := v.ElemZero(td)
		// Go's makeslice measures BYTES, so a zero-size element
		// allocates 0 for any len — `make([]struct{}, maxInt)`
		// succeeds ($GOROOT/test/fixedbugs/issue29190.go). A huge
		// virtual slice keeps the logical length instead of
		// materializing elements it would OOM on.
		const maxSliceElems = 1 << 32
		if n > maxSliceElems || cap > maxSliceElems {
			if n >= 0 && cap >= n && runtime.IsZeroSizeValue(zero) {
				return runtime.NewVirtualSlice(n, cap, zero, td), nil
			}
		}
		if n < 0 || n > maxSliceElems {
			panic(runtime.MakeslicePanic("len"))
		}
		if cap < n || cap > maxSliceElems {
			panic(runtime.MakeslicePanic("cap"))
		}
		if runtime.ByteSliceTyp(td) {
			return runtime.NewByteSlice(make([]byte, n, cap), td), nil
		}
		// the spare capacity holds zeros too: `s[:cap(s)]` and
		// reflect's SetLen expose it, and Go zero-fills the whole
		// backing array.
		el := make([]runtime.Value, n, cap)
		for i, all := 0, el[:cap]; i < len(all); i++ {
			all[i] = v.Copy(zero)
		}
		return runtime.NewSlice(el, td), nil
	case runtime.KindMap:
		return v.NewMap(td), nil
	case runtime.KindChan:
		buf := int64(0)
		if len(args) > 1 {
			buf = hostbridge.Int64Of(runtime.Unwrap(args[1]))
		}
		return &runtime.Chan{C: make(chan runtime.Value, int(buf)), Typ: td}, nil
	default:
		return nil, fmt.Errorf("make of kind %d", td.Kind)
	}
}
