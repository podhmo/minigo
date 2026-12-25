package sort

import (
	"fmt"
	"reflect"
	gsort "sort"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdfmt "github.com/podhmo/minigo/internal/stdlib/fmt"
	"github.com/podhmo/minigo/internal/vm"
)

// scriptSortable adapts a script value to a host sort.Interface through its
// Len, Less and Swap members, bound when the value was converted. For a view
// such as sort.IntSlice(xs) they run on the elements of xs.
type scriptSortable struct {
	vc                    runtime.VMCaller
	recv                  runtime.Value
	lenFn, lessFn, swapFn runtime.Value
}

// ScriptValue hands script code its own value back when it reads the adapter.
func (s *scriptSortable) ScriptValue() runtime.Value { return s.recv }

// Format prints the script value where fmt reaches the adapter inside a host
// value: the result of sort.Reverse prints its argument.
func (s *scriptSortable) Format(f fmt.State, verb rune) {
	stdfmt.NewFmtValue(s.vc, s.recv).Format(f, verb)
}

func (s *scriptSortable) Len() int {
	return int(stdlib.Int64Of(hostbridge.CallOrPanic(s.vc, s.lenFn, nil)))
}

func (s *scriptSortable) Less(i, j int) bool {
	return hostbridge.CallBool(s.vc, s.lessFn, int64(i), int64(j))
}

func (s *scriptSortable) Swap(i, j int) {
	hostbridge.CallOrPanic(s.vc, s.swapFn, []runtime.Value{int64(i), int64(j)})
}

// sortableOf is the argument x of the function name as a host sort.Interface.
// A nil interface stays nil, so using it panics as in Go.
func sortableOf(vc runtime.VMCaller, name string, x runtime.Value) (gsort.Interface, error) {
	switch v := payload(x).(type) {
	case nil, runtime.Nil, *runtime.IfaceNil:
		return nil, nil
	case *runtime.GoValue:
		if data, ok := v.V.(gsort.Interface); ok {
			return data, nil
		}
	}
	s := &scriptSortable{vc: vc, recv: x}
	for _, m := range []struct {
		name string
		fn   *runtime.Value
	}{{"Len", &s.lenFn}, {"Less", &s.lessFn}, {"Swap", &s.swapFn}} {
		fn, ok := runtime.IfaceMember(vc, x, m.name)
		if !ok {
			return nil, fmt.Errorf("%s: %T does not implement sort.Interface", name, x)
		}
		*m.fn = fn
	}
	return s, nil
}

// payload is what x holds below its type tags and pointers.
func payload(x runtime.Value) runtime.Value {
	for {
		x = runtime.Unwrap(x)
		if _, isHost := x.(*runtime.GoValue); isHost {
			return x
		}
		next, ok := runtime.Deref(x)
		if !ok {
			return x
		}
		x = next
	}
}

var reverseType = reflect.TypeOf(gsort.Reverse(nil))

// reversed is the argument data was made from when sort.Reverse returned it.
func reversed(data gsort.Interface) (inner gsort.Interface, ok bool) {
	rv := reflect.ValueOf(data)
	if data == nil || rv.Type() != reverseType || rv.IsNil() {
		return nil, false
	}
	inner, _ = rv.Elem().Field(0).Interface().(gsort.Interface)
	return inner, true
}

// withSortable calls fn with data prepared for one sort on the calling VM.
// A view is handed over as one host copy, whose changes are written back when
// fn returns, instead of calling back for every element; a script value kept
// by an earlier sort.Reverse is called through vc.
func withSortable(vc runtime.VMCaller, data gsort.Interface, fn func(gsort.Interface)) error {
	if inner, ok := reversed(data); ok {
		return withSortable(vc, inner, func(d gsort.Interface) { fn(gsort.Reverse(d)) })
	}
	s, ok := data.(*scriptSortable)
	if !ok {
		fn(data)
		return nil
	}
	if done, err := vm.WithSortableView(vc, s.recv, fn); done {
		return err
	}
	onVC := *s
	onVC.vc = vc
	fn(&onVC)
	return nil
}

// ifaceFunc binds a function over one sort.Interface argument.
func ifaceFunc(name string, fn func(gsort.Interface) runtime.Value) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (res runtime.Value, err error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%s needs 1 arg, got %d", name, len(args))
		}
		data, err := sortableOf(vc, name, args[0])
		if err != nil {
			return nil, err
		}
		err = withSortable(vc, data, func(d gsort.Interface) { res = fn(d) })
		return res, err
	}}
}

// reverse binds sort.Reverse. The result keeps the script value rather than
// a host copy, so that sorting it reorders the caller's elements.
func reverse() *runtime.BuiltinFunc {
	const name = "sort.Reverse"
	return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%s needs 1 arg, got %d", name, len(args))
		}
		data, err := sortableOf(vc, name, args[0])
		if err != nil {
			return nil, err
		}
		return &runtime.GoValue{V: gsort.Reverse(data)}, nil
	}}
}

// find binds sort.Find.
func find() *runtime.BuiltinFunc {
	const name = "sort.Find"
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%s needs 2 args, got %d", name, len(args))
		}
		n := int(stdlib.Int64Of(hostbridge.GoNative(args[0])))
		i, found := gsort.Find(n, func(i int) int {
			return int(stdlib.Int64Of(hostbridge.CallOrPanic(vc, args[1], []runtime.Value{int64(i)})))
		})
		return &runtime.Tuple{Elems: []runtime.Value{int64(i), found}}, nil
	}}
}
