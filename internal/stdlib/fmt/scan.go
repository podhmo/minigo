package stdfmt

import (
	"fmt"
	"reflect"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
)

// scanFn adapts fmt's Scan family: the out-params arrive as script refs,
// which host fmt cannot store through, so each is mirrored into a host
// variable of the pointee's type, the real fmt call scans into those, and
// each result is written back through the ref. heads counts the leading
// non-pointer args (a format string or reader); headFn converts any
// prefix of them it needs to (nil: none) and scanFn goNatives the rest,
// so a converter like scanReader never has to know the arg count.
func scanFn(name string, heads int, headFn func(runtime.MemberCaller, []runtime.Value) ([]any, error), target any, call func(head, ptrs []any) (int, error)) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, Target: target, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) < heads {
			return nil, fmt.Errorf("%s needs at least %d args, got %d", name, heads, len(args))
		}
		var head []any
		if headFn != nil {
			var err error
			if head, err = headFn(v, args[:heads]); err != nil {
				return nil, err
			}
		}
		for i := len(head); i < heads; i++ {
			head = append(head, hostbridge.GoNative(args[i]))
		}
		ptrs := make([]any, len(args)-heads)
		tds := make([]*runtime.TypeDef, len(args)-heads)
		for i, ref := range args[heads:] {
			cur, ok := runtime.Deref(ref)
			if !ok {
				return stdlib.RetErr(0, fmt.Errorf("%s: argument %d is not a pointer", name, i+heads+1))
			}
			// the host mirror erases the pointee's declared tag —
			// `var m MyInt; Sscan("5", &m)` — so capture it for the
			// write-back below. The mirror itself must also follow the
			// declared type: a script int's payload is int64, but host fmt
			// scanning into *int64 returns a host int64 box, which no longer
			// assigns to the declared int slot.
			tds[i] = stdlib.PointeeDeclTyp(ref)
			if tds[i] == nil {
				tds[i] = runtime.TagOf(cur)
			}
			var t reflect.Type
			scanTd := tds[i]
			if scanTd != nil {
				if ut, err := v.Underlying(scanTd); err == nil && ut != nil {
					scanTd = ut
				}
			}
			if bn := runtime.BasicNameOf(scanTd); bn != "" {
				t = runtime.HostBasicType(runtime.BasicTypedef(bn))
			}
			if t == nil && tds[i] != nil {
				t = runtime.HostReflectType(tds[i])
			}
			if t == nil {
				t = reflect.TypeOf(hostbridge.GoNative(cur))
			}
			if t == nil {
				return stdlib.RetErr(0, fmt.Errorf("%s: cannot infer scan target type: argument %d", name, i+heads+1))
			}
			rv := reflect.New(t)
			// Seed with the current pointee: gc leaves args the scan
			// never reached (or failed to store) untouched. Script ints
			// ride in the int64 payload domain, so seeding a declared int
			// mirror needs the conversion the assignment itself would use.
			seed := reflect.ValueOf(hostbridge.GoNative(cur))
			switch {
			case !seed.IsValid():
			case seed.Type().AssignableTo(t):
				rv.Elem().Set(seed)
			case seed.Type().ConvertibleTo(t):
				rv.Elem().Set(seed.Convert(t))
			}
			ptrs[i] = rv.Interface()
		}
		n, err := call(head, ptrs)
		// gc stores whatever it managed to scan even on error, so the
		// write-back runs unconditionally.
		for i, ref := range args[heads:] {
			out := stdlib.ScriptVal(reflect.ValueOf(ptrs[i]).Elem().Interface())
			if tds[i] != nil {
				out = runtime.Tag(tds[i], out)
			}
			runtime.SetRef(ref, out)
		}
		return stdlib.RetErr(n, err)
	}}
}

// scanReader converts an Fscan family's leading reader arg, accepting
// both host io.Reader values and script-defined readers.
func scanReader(ad *stdio.Adapters, v runtime.MemberCaller, args []runtime.Value) ([]any, error) {
	r, err := ad.AsReaderVM(v, args[0])
	if err != nil {
		return nil, err
	}
	return []any{r}, nil
}
