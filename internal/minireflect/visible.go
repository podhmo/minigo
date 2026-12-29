package minireflect

import (
	"fmt"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// visibleFields is reflect.VisibleFields.
func (e *Env) visibleFields(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.VisibleFields needs 1 arg, got %d", len(args))
	}
	t := asRType(args[0])
	if t == nil {
		plain("reflect: VisibleFields(nil)")
	}
	if t.Kind() != reflect.Struct {
		plain("reflect.VisibleFields of non-struct type")
	}
	w := visibleWalker{byName: map[string]int{}, visiting: map[string]bool{}}
	w.walk(t)
	elems := make([]runtime.Value, 0, len(w.fields))
	for _, f := range w.fields {
		if f.Name != "" {
			elems = append(elems, &runtime.GoValue{V: f})
		}
	}
	return runtime.NewSlice(elems, &runtime.TypeDef{Kind: runtime.KindSlice, Elem: e.facadeTyp[reflect.TypeFor[*StructField]()]}), nil
}

// visibleWalker collects the fields of a struct in index preorder. A field
// that a shallower one hides, or that ties with one of its depth, has its
// name cleared.
type visibleWalker struct {
	byName   map[string]int
	visiting map[string]bool // by type key
	fields   []*StructField
	index    []int
}

func (w *visibleWalker) walk(t *RType) {
	if w.visiting[t.key] {
		return
	}
	w.visiting[t.key] = true
	defer delete(w.visiting, t.key)
	for i := range t.NumField() {
		f := t.Field(i)
		w.index = append(w.index, i)
		add := true
		if at, ok := w.byName[f.Name]; ok {
			old := w.fields[at]
			add = len(w.index) < len(old.Index)
			if len(w.index) <= len(old.Index) {
				old.Name = ""
			}
		}
		if add {
			kept := *f
			kept.Index = append([]int(nil), w.index...)
			w.byName[f.Name] = len(w.fields)
			w.fields = append(w.fields, &kept)
		}
		if f.Anonymous && f.Type != nil {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				w.walk(ft)
			}
		}
		w.index = w.index[:len(w.index)-1]
	}
}

// swapper is reflect.Swapper.
func (e *Env) swapper(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.Swapper needs 1 arg, got %d", len(args))
	}
	v := e.valueOfValue(vc, args[0])
	if v.Kind() != reflect.Slice {
		trap("call of Swapper on %s Value", v.kindStr())
	}
	swap := func(i, j int) { reflect.Swapper(v.rv.Interface())(i, j) }
	if !v.host() {
		swap = func(i, j int) {
			if n := v.Len(); uint(i) >= uint(n) || uint(j) >= uint(n) {
				plain("reflect: slice index out of range")
			}
			a, b := v.Index(i), v.Index(j)
			x, y := runtime.Copy(a.get()), runtime.Copy(b.get())
			a.set(y)
			b.set(x)
		}
	}
	return e.fn("reflect.Swapper", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("the func of reflect.Swapper needs 2 args, got %d", len(args))
		}
		swap(int(intOf(args[0])), int(intOf(args[1])))
		return nil, nil
	}), nil
}
