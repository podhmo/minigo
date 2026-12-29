// Package stdunsafe is the lazy installer for the bound "unsafe" package
// (P2-12): sizes/offsets answer from DECLARED types through minireflect,
// pointer args ride &s[i] refs so zero-copy string packing holds.
package stdunsafe

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"reflect"
	"sync"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind, hooks minireflect.Hooks) {
	// unsafe/runtime: the fixed runtime primitives source cannot reach
	// (plan §11). Sizes are 64-bit host approximations over the boxed
	// representation; NumGoroutine is pinned to 1 — the VM is
	// single-threaded by design.
	// unsafe.StringData interns each string's byte backing so the same
	// string value resolves to the same element pointer — pointer
	// identity for a shared backing is the only guarantee unsafe offers
	// here, and it is what callers like x/tools' stringptr rely on.
	// Every goroutine and Call of the engine shares the table.
	var strDataMu sync.Mutex
	strDataBacks := map[string]*runtime.Slice{}
	isStrData := map[*runtime.Slice]bool{} // the slices in strDataBacks
	// the bytes of a string never change, so a copy of them is as good as a
	// view, whatever the code does with it
	fromString := func(p runtime.Value) bool {
		ref, ok := runtime.Unwrap(p).(*runtime.IndexRef)
		if !ok {
			return false
		}
		back, ok := ref.Base.(*runtime.Slice)
		strDataMu.Lock()
		defer strDataMu.Unlock()
		return ok && isStrData[back]
	}

	var words minireflect.IfaceWords

	// Each engine owns its bound unsafe package: adopting the package
	// rewrites a typedef's Pkg, so the shell cannot be process-global.
	unsafePointerTD := &runtime.TypeDef{
		Name: "unsafe.Pointer",
		Kind: runtime.KindPointer,
		Elem: &runtime.TypeDef{Name: "unsafe.ArbitraryType", Kind: runtime.KindNamedBasic},
	}
	uintptrTyp := &runtime.TypeDef{Name: "uintptr", Kind: runtime.KindNamedBasic}

	slice := func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		n := int(stdlib.Int64Of(hostbridge.GoNative(args[1])))
		// a nil pointer with len 0 is legal and reports the nil slice
		// (Go panics only when len != 0) — typed nils keep their
		// element type so the result is still a []T nil.
		if tn, ok := runtime.Unwrap(args[0]).(*runtime.TypedNil); ok && tn.Typ != nil && tn.Typ.Kind == runtime.KindPointer {
			if n == 0 {
				return &runtime.TypedNil{Typ: sliceTypFromPtr(tn.Typ)}, nil
			}
			return nil, errors.New("unsafe: ptr is nil and len is not zero")
		}
		var typ *runtime.TypeDef
		if ref, ok := runtime.Unwrap(args[0]).(*runtime.IndexRef); ok {
			if sl := ref.Slice(); sl != nil {
				typ = sliceTypFromPtr(sl.Typ)
			}
		}
		if _, ok := runtime.NumberPtrOf(args[0]); ok {
			return nil, errors.New("unsafe.Slice: the pointer is to memory that holds numbers of another type, and a slice of it is supported only for unsafe.Slice((*T)(p), n) that is read")
		}
		view, err := stdlib.UnsafeSlice(args[0], args[1], typ)
		if err != nil {
			return nil, err
		}
		if view == nil {
			return &runtime.TypedNil{Typ: typ}, nil
		}
		return view, nil
	}

	sliceAs := func(readOnly bool) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			ptd, ok := args[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("unsafe: %T is not a type", args[0])
			}
			n := stdlib.Int64Of(hostbridge.GoNative(args[2]))
			if view, ok, err := minireflect.ViewSlice(hooks, vc, ptd, sliceTypFromPtr(ptd), args[1], n, readOnly || fromString(args[1])); ok || err != nil {
				return view, err
			}
			p, err := vc.Convert(ptd, args[1]) // an ordinary (*T)(p)
			if err != nil {
				return nil, err
			}
			return slice(vc, []runtime.Value{p, args[2]})
		}
	}

	bind("unsafe", map[string]runtime.Value{
		// unsafe.Pointer: a named pointer to the opaque ArbitraryType.
		// Values carry it as a Named tag over the real ref, so *T <->
		// unsafe.Pointer conversions keep write-through and identity.
		// The Elem marker is unresolvable on purpose: the coercion
		// funnels reject a direct `*p`/`u = &x` like gc does, and the
		// conversion paths special-case the name before any pointee
		// check runs.
		"Pointer": unsafePointerTD,
		"Sizeof": &runtime.BuiltinFunc{Name: "unsafe.Sizeof", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			// gc's result is an untyped uintptr constant — the closest
			// runtime shape is an int64 tagged uintptr.
			return runtime.Tag(uintptrTyp, unsafeSizeOf(hooks, args[0], unsafeStaticTyp(hooks, args))), nil
		}},
		"Alignof": &runtime.BuiltinFunc{Name: "unsafe.Alignof", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return runtime.Tag(uintptrTyp, unsafeAlignOf(hooks, args[0], unsafeStaticTyp(hooks, args))), nil
		}},
		"Offsetof": &runtime.BuiltinFunc{Name: "unsafe.Offsetof", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			// The compiler rewrites unsafe.Offsetof(s.f) to pass the
			// base and the field name — the selector's value alone
			// cannot name its field.
			if len(args) != 2 {
				return nil, errors.New("unsafe.Offsetof requires a field selector operand")
			}
			name, ok := unsafeStringArg(args[1])
			if !ok {
				return nil, errors.New("unsafe.Offsetof requires a field selector operand")
			}
			off, err := unsafeFieldOffset(hooks, args[0], name)
			if err != nil {
				return nil, err
			}
			return runtime.Tag(uintptrTyp, int64(off)), nil
		}},
		"Add": &runtime.BuiltinFunc{Name: "unsafe.Add", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return unsafeAdd(hooks, vc, unsafePointerTD, args)
		}},
		// not a member of Go's package, and no script can spell it: the compiler calls it for a
		// conversion that is only read through.
		"View·As": &runtime.BuiltinFunc{Name: "unsafe.View·As", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			ptd, ok := args[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("unsafe: %T is not a type", args[0])
			}
			if n, ok := args[1].(*runtime.Named); !ok || n.Typ != unsafePointerTD {
				return vc.Convert(ptd, args[1]) // an ordinary (*T)(p)
			}
			if view, ok, err := minireflect.ViewIface(hooks, &words, vc, ptd, args[1]); ok || err != nil {
				return view, err
			}
			if view, ok, err := minireflect.ViewAs(hooks, vc, ptd, args[1]); ok || err != nil {
				return view, err
			}
			return vc.Convert(ptd, args[1])
		}},
		// the same for a pointer that a variable keeps, but only reads through: it is a view
		// of an interface variable or of a number as an array, or an ordinary conversion
		"ViewIface·As": &runtime.BuiltinFunc{Name: "unsafe.ViewIface·As", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			ptd, ok := args[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("unsafe: %T is not a type", args[0])
			}
			if view, ok, err := minireflect.ViewIface(hooks, &words, vc, ptd, args[1]); ok || err != nil {
				return view, err
			}
			if minireflect.IsArrayPtr(hooks, ptd) {
				if view, ok, err := minireflect.ViewAs(hooks, vc, ptd, args[1]); ok || err != nil {
					return view, err
				}
			}
			return vc.Convert(ptd, args[1])
		}},
		// the same for a pointer to a struct of two words, which may show the words of
		// an interface variable
		"IfacePtr·As": &runtime.BuiltinFunc{Name: "unsafe.IfacePtr·As", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			ptd, ok := args[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("unsafe: %T is not a type", args[0])
			}
			if p, ok := minireflect.IfacePtr(hooks, &words, vc, ptd, args[1]); ok {
				return p, nil
			}
			return vc.Convert(ptd, args[1])
		}},
		// the store that the compiler makes of *(*T)(p) = v for a number type T, or for a
		// composite literal v
		"Store·As": &runtime.BuiltinFunc{Name: "unsafe.Store·As", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			ptd, ok := args[0].(*runtime.TypeDef)
			if !ok {
				return nil, fmt.Errorf("unsafe: %T is not a type", args[0])
			}
			if ok, err := minireflect.StoreIface(hooks, vc, ptd, args[1], args[2]); ok || err != nil {
				return runtime.NIL, err
			}
			if ok, err := minireflect.StoreAs(hooks, vc, ptd, args[1], args[2]); ok || err != nil {
				return runtime.NIL, err
			}
			ref, err := vc.Convert(ptd, args[1]) // an ordinary (*T)(p)
			if err != nil {
				return nil, err
			}
			switch runtime.Unwrap(ref).(type) {
			case runtime.Nil, *runtime.TypedNil:
				panic(runtime.NilDerefPanic())
			}
			if !runtime.SetRef(runtime.Unwrap(ref), args[2]) {
				return nil, errors.New("unsafe: cannot store through the pointer")
			}
			return runtime.NIL, nil
		}},
		// Element pointers are &s[i] refs over a script slice, so the
		// StringData/String and SliceData/Slice round trips used for
		// zero-copy string packing (x/tools' event labels) hold.
		"StringData": &runtime.BuiltinFunc{Name: "unsafe.StringData", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			str, _ := runtime.Unwrap(args[0]).(string)
			if str == "" {
				// "" still yields a (zero-length) element ref: Go leaves its
				// result unspecified, and a nil would not convert to a
				// pointer type over unsafe.Pointer (label's stringptr).
				str = "\x00"
			}
			strDataMu.Lock()
			back := strDataBacks[str]
			if back == nil {
				back = unsafeBytes(str)
				strDataBacks[str] = back
				isStrData[back] = true
			}
			strDataMu.Unlock()
			return &runtime.IndexRef{Base: back, Key: int64(0)}, nil
		}},
		"SliceData": &runtime.BuiltinFunc{Name: "unsafe.SliceData", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			sl, ok := runtime.Unwrap(args[0]).(*runtime.Slice)
			if !ok {
				return runtime.NIL, nil
			}
			// an empty slice still points at its memory
			return &runtime.IndexRef{Base: sl.Reslice(0, sl.Cap(), sl.Cap(), sl.Typ, true), Key: int64(0)}, nil
		}},
		"String": &runtime.BuiltinFunc{Name: "unsafe.String", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if stdlib.Int64Of(hostbridge.GoNative(args[1])) < 0 {
				panic(&runtime.Panic{Value: &runtime.RuntimeError{Msg: "unsafe.String: len out of range"}})
			}
			view, err := stdlib.UnsafeSlice(args[0], args[1], nil)
			if err != nil {
				return nil, err
			}
			if view == nil {
				return "", nil
			}
			return string(stdlib.ByteSlice(view)), nil
		}},
		"Slice": &runtime.BuiltinFunc{Name: "unsafe.Slice", Fn: slice},
		// what the compiler makes of unsafe.Slice((*T)(p), n), the second where
		// the slice is only read
		"Slice·As":     &runtime.BuiltinFunc{Name: "unsafe.Slice·As", Fn: sliceAs(false)},
		"SliceRead·As": &runtime.BuiltinFunc{Name: "unsafe.SliceRead·As", Fn: sliceAs(true)},
		// what it makes of unsafe.String((*byte)(p), n): the string is a copy
		"String·As": &runtime.BuiltinFunc{Name: "unsafe.String·As", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if stdlib.Int64Of(hostbridge.GoNative(args[2])) < 0 {
				panic(&runtime.Panic{Value: &runtime.RuntimeError{Msg: "unsafe.String: len out of range"}})
			}
			view, err := sliceAs(true)(vc, args)
			if err != nil {
				return nil, err
			}
			sl, ok := runtime.Unwrap(view).(*runtime.Slice)
			if !ok {
				return "", nil // of a nil pointer
			}
			return string(stdlib.ByteSlice(sl)), nil
		}},
	})
}

// unsafeSizeOf reports unsafe.Sizeof on amd64: the answer comes from the
// operand's DECLARED type — a struct's fields pad per their declared
// widths, an array's element type sizes it — never the runtime values
// slots happen to hold. Operands without a recoverable typedef (untyped
// literals, host boxes) fall back to the boxed representation's width.
// unsafeStaticTyp reads the declared typedefs the compiler attaches
// to an unsafe.Sizeof/Alignof call: args[1] is the operand's own
// static typedef (nil when the operand has no static type), args[2]
// the indexed container's for a `c[i]` operand — the operand's
// declared type is the container's element type.
func unsafeStaticTyp(hooks minireflect.Hooks, args []runtime.Value) *runtime.TypeDef {
	if len(args) > 2 {
		if ctd, ok := args[2].(*runtime.TypeDef); ok && ctd != nil {
			// parr[i] auto-derefs a pointer container: peel the stars
			// so the element typedef comes from the indexed base.
			for ctd.Kind == runtime.KindPointer {
				next, err := hooks.ElemOf(ctd)
				if err != nil || next == nil || next == ctd {
					break
				}
				ctd = next
			}
			// Only a real container yields an element type — a
			// string's is not byte in this typedef model, and a
			// non-container's own typedef is not an answer.
			container := ctd.Kind == runtime.KindSlice || ctd.Kind == runtime.KindArray ||
				ctd.Kind == runtime.KindMap || ctd.Kind == runtime.KindChan
			if !container {
				switch runtime.TypeExpr(ctd).(type) {
				case *ast.ArrayType, *ast.MapType, *ast.ChanType:
					container = true
				}
			}
			if container {
				if etd, err := hooks.ElemOf(ctd); err == nil && etd != nil {
					return etd
				}
			}
		}
	}
	if len(args) > 1 {
		if td, ok := args[1].(*runtime.TypeDef); ok {
			return td
		}
	}
	return nil
}

func unsafeSizeOf(hooks minireflect.Hooks, v runtime.Value, declared *runtime.TypeDef) int64 {
	if declared != nil {
		if declared.HostNew != nil {
			// a host-bound type's layout lives in reflect — its typedef
			// has no script field list. HostNew allocates a pointer —
			// peel it to the value type.
			rt := runtime.HostType(declared)
			for rt.Kind() == reflect.Pointer {
				rt = rt.Elem()
			}
			return int64(rt.Size())
		}
		return int64(minireflect.SizeOf(hooks, declared))
	}
	if td := sizeDeclTyp(v); td != nil {
		return int64(minireflect.SizeOf(hooks, td))
	}
	switch x := v.(type) {
	case bool:
		return 1
	case int64, float64:
		return 8
	case complex128:
		return 16
	case string:
		return 16
	case *runtime.Slice:
		return 24
	case *runtime.Map, *runtime.Chan, *runtime.Cell:
		return 8
	case *runtime.GoValue:
		// a host box knows its real size — complex128 materializes
		// to a GoValue, pointer-shaped boxes report 8.
		if t := reflect.TypeOf(x.V); t != nil {
			return int64(t.Size())
		}
		return 8
	case *runtime.UConst:
		if mv, err := runtime.UConstNative(x); err == nil && mv != x {
			return unsafeSizeOf(hooks, mv, nil)
		}
		return 8
	case runtime.Nil, *runtime.IfaceNil:
		return 16 // interface pair
	default:
		return 8 // pointer-sized boxes
	}
}

func unsafeAlignOf(hooks minireflect.Hooks, v runtime.Value, declared *runtime.TypeDef) int64 {
	if declared != nil {
		if declared.HostNew != nil {
			rt := runtime.HostType(declared)
			for rt.Kind() == reflect.Pointer {
				rt = rt.Elem()
			}
			return int64(rt.Align())
		}
		return int64(minireflect.AlignOf(hooks, declared))
	}
	if td := sizeDeclTyp(v); td != nil {
		return int64(minireflect.AlignOf(hooks, td))
	}
	if n := unsafeSizeOf(hooks, v, nil); n < 8 {
		if n < 1 {
			return 1 // alignment is always at least 1
		}
		return n
	}
	return 8
}

// unsafeAdd is unsafe.Add(ptr, n). The compiler also calls it, as
// (ptr, n, m), for unsafe.Pointer(uintptr(ptr) + n - m), where the
// pointer the integer came from is still in sight. The result is a pointer into the same variable
// when n reaches a field or an element, and otherwise a bare address,
// which can be compared and printed but not dereferenced.
func unsafeAdd(hooks minireflect.Hooks, vc runtime.VMCaller, unsafePointerTD *runtime.TypeDef, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("unsafe.Add needs 2 args, got %d", len(args))
	}
	n := stdlib.Int64Of(hostbridge.GoNative(args[1]))
	if len(args) == 3 {
		n -= stdlib.Int64Of(hostbridge.GoNative(args[2]))
	}
	table, ok := vc.(interface {
		PointerAddr(runtime.Value) (uint64, bool)
	})
	if !ok {
		return nil, errors.New("unsafe.Add: not available here")
	}
	if ref, ok := minireflect.PointerAdd(hooks, vc, args[0], n); ok {
		return runtime.Tag(unsafePointerTD, ref), nil
	}
	addr, ok := table.PointerAddr(args[0])
	if !ok {
		return nil, fmt.Errorf("unsafe.Add: cannot take the address of %T", args[0])
	}
	if addr += uint64(n); addr == 0 {
		return &runtime.TypedNil{Typ: unsafePointerTD}, nil
	}
	return runtime.Tag(unsafePointerTD, int64(addr)), nil
}

// unsafeStringArg reads a string-valued builtin argument — the field
// name the compiler emits for unsafe.Offsetof(s.f). Named and
// cell-boxed strings unwrap like they do everywhere else.
func unsafeStringArg(v runtime.Value) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case *runtime.UConst:
		if x.V != nil && x.V.Kind() == constant.String {
			return constant.StringVal(x.V), true
		}
	case *runtime.Named:
		return unsafeStringArg(x.V)
	case *runtime.Cell:
		return unsafeStringArg(x.Value())
	}
	return "", false
}

// unsafeFieldOffset reports the byte offset of a named field in a
// struct base, laid out by the fields' DECLARED types — minireflect's
// fieldOffset machinery, shared with reflect's StructField.Offset.
// (Computing offsets from the runtime values fields happen to hold
// misplaces every later field: an `any` holding an int64 read as 8
// where the declared interface pair is 16.) A host-boxed struct answers
// through reflect's real field offset instead.
func unsafeFieldOffset(hooks minireflect.Hooks, base runtime.Value, name string) (int64, error) {
	switch x := base.(type) {
	case *runtime.TypeDef:
		// a statically-resolved base arrives as its typedef — a nil
		// *Pair still offsets Pair's field. Peel the stars; a
		// non-struct typedef has no fields.
		td := x
		for td.Kind == runtime.KindPointer {
			next, err := hooks.ElemOf(td)
			if err != nil || next == nil || next == td {
				break
			}
			td = next
		}
		if td.HostNew != nil {
			// a host-bound struct's layout lives in reflect — its
			// typedef has no script field list.
			rt := runtime.HostType(td)
			for rt.Kind() == reflect.Pointer {
				rt = rt.Elem()
			}
			if rt.Kind() == reflect.Struct {
				if sf, ok := rt.FieldByName(name); ok {
					return int64(sf.Offset), nil
				}
			}
			return 0, fmt.Errorf("unsafe.Offsetof: %s has no field %s", rt, name)
		}
		off, err := minireflect.OffsetOf(hooks, td, name)
		if err != nil {
			return 0, err
		}
		return int64(off), nil
	case *runtime.Cell:
		return unsafeFieldOffset(hooks, x.Value(), name)
	case *runtime.Named:
		return unsafeFieldOffset(hooks, x.V, name)
	case *runtime.Struct:
		if x.Def == nil {
			break
		}
		off, err := minireflect.OffsetOf(hooks, x.Def, name)
		if err != nil {
			return 0, err
		}
		return int64(off), nil
	case *runtime.GoValue:
		rv := reflect.ValueOf(x.V)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			rv = rv.Elem()
		}
		if rv.IsValid() && rv.Kind() == reflect.Struct {
			if sf, ok := rv.Type().FieldByName(name); ok {
				return int64(sf.Offset), nil
			}
			return 0, fmt.Errorf("unsafe.Offsetof: %s has no field %s", rv.Type(), name)
		}
	}
	return 0, fmt.Errorf("unsafe.Offsetof is not supported for %T", base)
}

// unsafeBytes copies str into a script []byte backing for StringData —
// the shared shape every string->[]byte projection produces
// (runtime.BytesOf).
func unsafeBytes(str string) *runtime.Slice {
	return runtime.BytesOf(str)
}

// sizeDeclTyp is the operand's declared type for unsafe.Sizeof/Alignof
// when the operand itself carries one (an untyped literal, a host box
// reports nil and the caller falls back to runtime-value widths).
func sizeDeclTyp(v runtime.Value) *runtime.TypeDef {
	switch v.(type) {
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef:
		// a pointer value: the operand's declared type is *T where T
		// is the pointee's declared type — the tag stamped on the box
		// belongs under the star (OpBox/OpLocalRef stamp the POINTEE's
		// typedef), it never answers the pointee's layout itself.
		var elem *runtime.TypeDef
		if c, ok := v.(*runtime.Cell); ok {
			elem = c.DeclaredTyp()
		}
		return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: elem}
	}
	return stdlib.ValueDeclTyp(v)
}

// sliceTypFromPtr maps a pointer/array/slice typedef to the unnamed
// []E typedef unsafe.Slice's result carries — never the named slice or
// the [N]E array the pointer was taken from.
func sliceTypFromPtr(td *runtime.TypeDef) *runtime.TypeDef {
	if td == nil {
		return nil
	}
	switch x := runtime.TypeExpr(td).(type) {
	case *ast.StarExpr:
		return &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: x.X}, Elem: td.Elem, Pkg: td.Pkg, File: td.File}
	case *ast.ArrayType:
		return &runtime.TypeDef{Kind: runtime.KindSlice, Anon: &ast.ArrayType{Elt: x.Elt}, Elem: td.Elem, Pkg: td.Pkg, File: td.File}
	}
	return td
}
