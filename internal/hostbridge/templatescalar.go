package hostbridge

import (
	"go/ast"
	"reflect"
	"strconv"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// A template prints a value of `type Status int` with its String or Error
// method and still compares it, tests it and formats it as an int. No type
// made at run time has a method, so the value crosses as one of the types
// declared here, which differ only in the slot that names the script type.
// A run whose templates see more such types than there are free slots gets
// the bare basic value for the rest.

// scriptScalar is a template's stand-in for a script value of a defined
// basic type with a String or Error method.
type scriptScalar interface {
	String() string
	script() runtime.Value
}

type (
	intStand[A, B slotDigit]    int
	uintStand[A, B slotDigit]   uint
	floatStand[A, B slotDigit]  float64
	stringStand[A, B slotDigit] string
	boolStand[A, B slotDigit]   bool
)

func (x intStand[A, B]) script() runtime.Value    { return slotOf[A, B]().value(int64(x)) }
func (x uintStand[A, B]) script() runtime.Value   { return slotOf[A, B]().value(int64(x)) }
func (x floatStand[A, B]) script() runtime.Value  { return slotOf[A, B]().value(float64(x)) }
func (x stringStand[A, B]) script() runtime.Value { return slotOf[A, B]().value(string(x)) }
func (x boolStand[A, B]) script() runtime.Value   { return slotOf[A, B]().value(bool(x)) }

func (x intStand[A, B]) String() string    { return slotOf[A, B]().print(x.script()) }
func (x uintStand[A, B]) String() string   { return slotOf[A, B]().print(x.script()) }
func (x floatStand[A, B]) String() string  { return slotOf[A, B]().print(x.script()) }
func (x stringStand[A, B]) String() string { return slotOf[A, B]().print(x.script()) }
func (x boolStand[A, B]) String() string   { return slotOf[A, B]().print(x.script()) }

// slotDigit is a digit of a slot number in base 8.
type slotDigit interface{ digit() int }

type (
	digit0 struct{}
	digit1 struct{}
	digit2 struct{}
	digit3 struct{}
	digit4 struct{}
	digit5 struct{}
	digit6 struct{}
	digit7 struct{}
)

func (digit0) digit() int { return 0 }
func (digit1) digit() int { return 1 }
func (digit2) digit() int { return 2 }
func (digit3) digit() int { return 3 }
func (digit4) digit() int { return 4 }
func (digit5) digit() int { return 5 }
func (digit6) digit() int { return 6 }
func (digit7) digit() int { return 7 }

// scalarSlot is the script type a slot stands for during one run.
type scalarSlot struct {
	td   *runtime.TypeDef
	text func(runtime.Value) string
}

func (s scalarSlot) value(x runtime.Value) runtime.Value {
	if s.td == nil {
		return x // kept by the script after the run
	}
	return runtime.Tag(s.td, x)
}

func (s scalarSlot) print(x runtime.Value) string {
	if s.text == nil {
		return ""
	}
	return s.text(x)
}

// scalarTypes are the types of one slot, by the kind of the script type.
type scalarTypes struct{ i, u, f, s, b reflect.Type }

func typesOf[A, B slotDigit]() scalarTypes {
	return scalarTypes{
		i: reflect.TypeFor[intStand[A, B]](),
		u: reflect.TypeFor[uintStand[A, B]](),
		f: reflect.TypeFor[floatStand[A, B]](),
		s: reflect.TypeFor[stringStand[A, B]](),
		b: reflect.TypeFor[boolStand[A, B]](),
	}
}

func rowOf[A slotDigit]() []scalarTypes {
	return []scalarTypes{
		typesOf[A, digit0](), typesOf[A, digit1](), typesOf[A, digit2](), typesOf[A, digit3](),
		typesOf[A, digit4](), typesOf[A, digit5](), typesOf[A, digit6](), typesOf[A, digit7](),
	}
}

var (
	slotTypes = sync.OnceValue(func() []scalarTypes {
		var all []scalarTypes
		for _, row := range [][]scalarTypes{
			rowOf[digit0](), rowOf[digit1](), rowOf[digit2](), rowOf[digit3](),
			rowOf[digit4](), rowOf[digit5](), rowOf[digit6](), rowOf[digit7](),
		} {
			all = append(all, row...)
		}
		return all
	})
	slotMu sync.RWMutex
	slots  [64]scalarSlot
)

func slotOf[A, B slotDigit]() scalarSlot {
	var a A
	var b B
	slotMu.RLock()
	defer slotMu.RUnlock()
	return slots[a.digit()*8+b.digit()]
}

// slotFor returns the number of the slot that stands for td in the run of n.
func (n *memberNames) slotFor(td *runtime.TypeDef, text func(runtime.Value) string) (int, bool) {
	if i, ok := n.slots[td]; ok {
		return i, true
	}
	slotMu.Lock()
	defer slotMu.Unlock()
	for i := range slots {
		if slots[i].td == nil {
			slots[i] = scalarSlot{td: td, text: text}
			if n.slots == nil {
				n.slots = map[*runtime.TypeDef]int{}
			}
			n.slots[td] = i
			return i, true
		}
	}
	return 0, false
}

// release frees the slots of a run that has ended.
func (n *memberNames) release() {
	slotMu.Lock()
	defer slotMu.Unlock()
	for _, i := range n.slots {
		slots[i] = scalarSlot{}
	}
	n.slots = nil
}

// nilSlotTag is the key of the struct tag that names the slot of the type of
// a nil pointer.
const nilSlotTag = "minigo"

// nilPointer is a nil pointer of type td for a template, which prints <nil>
// for it and <no value> for no value. It points to a struct with the exported
// fields of the script struct, so that an error about one says that the
// pointer is nil.
func (n *memberNames) nilPointer(td *runtime.TypeDef, vc runtime.VMCaller) (any, bool) {
	if n == nil || td == nil || td.Kind != runtime.KindPointer {
		return nil, false
	}
	i, ok := n.slotFor(td, nil)
	if !ok {
		return nil, false
	}
	fields := []reflect.StructField{{
		Name: "_", PkgPath: "github.com/podhmo/minigo/internal/vm", Type: reflect.TypeFor[struct{}](),
		Tag: reflect.StructTag(nilSlotTag + ":" + strconv.Quote(strconv.Itoa(i))),
	}}
	if et, err := vc.ElemOf(td); err == nil && et != nil {
		for _, name := range et.Fields {
			if ast.IsExported(name) {
				fields = append(fields, reflect.StructField{Name: name, Type: anyType})
			}
		}
	}
	return reflect.Zero(reflect.PointerTo(reflect.StructOf(fields))).Interface(), true
}

// scriptNil is the nil pointer of the script that x, made by
// [memberNames.nilPointer], stands for.
func scriptNil(x reflect.Value) (runtime.Value, bool) {
	if x.Kind() != reflect.Pointer || !x.IsNil() {
		return nil, false
	}
	t := x.Type().Elem()
	if t.Kind() != reflect.Struct || t.Name() != "" || t.NumField() == 0 {
		return nil, false
	}
	i, err := strconv.Atoi(t.Field(0).Tag.Get(nilSlotTag))
	if err != nil || i < 0 || i >= len(slots) {
		return nil, false
	}
	slotMu.RLock()
	defer slotMu.RUnlock()
	if slots[i].td == nil {
		return runtime.NIL, true
	}
	return &runtime.TypedNil{Typ: slots[i].td}, true
}

// scalarType is the type x crosses as when x is a value of a script type
// over a basic type, with a String or Error method, and a template runs.
func (h *HostMarshal) scalarType(x runtime.Value, vc runtime.VMCaller) reflect.Type {
	n, ok := x.(*runtime.Named)
	if h.names == nil || !ok || n.Typ == nil || n.Typ.HostNew != nil || n.Typ.HostScalar != nil {
		return nil
	}
	switch n.V.(type) {
	case int64, float64, string, bool:
	default:
		return nil
	}
	base := HostBasicTypes[runtime.BasicNameOf(n.Typ)]
	if base == nil {
		return nil
	}
	if set, _ := vc.MethodSetOf(n); !set["String"] && !set["Error"] {
		return nil
	}
	i, ok := h.names.slotFor(n.Typ, func(x runtime.Value) string {
		for _, name := range []string{"Error", "String"} {
			s, ok, p := runtime.IfaceCallStringPanic(vc, x, name)
			if p != nil {
				panic(runtime.PanicPrintString(p))
			}
			if ok {
				return s
			}
		}
		return ""
	})
	if !ok {
		return nil
	}
	t := slotTypes()[i]
	switch v := reflect.Zero(base); {
	case v.CanInt():
		return t.i
	case v.CanUint():
		return t.u
	case v.CanFloat():
		return t.f
	case v.Kind() == reflect.String:
		return t.s
	case v.Kind() == reflect.Bool:
		return t.b
	}
	return nil
}

// templateScalar is x as a value of its [HostMarshal.scalarType].
func (h *HostMarshal) templateScalar(x *runtime.Named, vc runtime.VMCaller) (any, bool) {
	rt := h.scalarType(x, vc)
	if rt == nil {
		return nil, false
	}
	rv, ok := convertBasic(x.V, rt)
	if !ok {
		return nil, false
	}
	return rv.Interface(), true
}

// scalarShape is rt, the host type of the container x, with the elements and
// keys a template prints with a method as their [HostMarshal.scalarType].
func (h *HostMarshal) scalarShape(x runtime.Value, rt reflect.Type, vc runtime.VMCaller) reflect.Type {
	if h.names == nil {
		return rt
	}
	switch x := x.(type) {
	case *runtime.Slice:
		if x.Virtual() || x.CompactBytes() || x.Len() == 0 {
			return rt
		}
		et := h.scalarType(x.Elem(0), vc)
		switch {
		case et == nil || rt != nil && rt.Elem().Kind() == reflect.Interface:
			return rt
		case rt != nil && rt.Kind() == reflect.Array:
			return reflect.ArrayOf(rt.Len(), et)
		}
		return reflect.SliceOf(et)
	case *runtime.Map:
		if x.Len() == 0 {
			return rt
		}
		k, e := x.At(0)
		kt, et := h.scalarType(k, vc), h.scalarType(e, vc)
		if kt == nil && et == nil || rt == nil && kt == nil {
			return rt
		}
		if rt == nil {
			return reflect.MapOf(kt, anyType)
		}
		if kt == nil || rt.Key().Kind() == reflect.Interface {
			kt = rt.Key()
		}
		if et == nil || rt.Elem().Kind() == reflect.Interface {
			et = rt.Elem()
		}
		return reflect.MapOf(kt, et)
	}
	return rt
}
