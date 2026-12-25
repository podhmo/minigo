package errors

import (
	"errors"
	"fmt"
	"go/ast"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// asCaller is what errors.As and AsType need of the engine.
type asCaller interface {
	runtime.VMCaller
	runtime.TypeAsserter
	runtime.PointerStorer
}

var errNoAsCaller = errors.New("errors.As requires a caller that asserts types")

// Install binds the errors intrinsics: New plus the chain-walking
// Is/As/Unwrap and the AsType generic.
func Install(bind stdlib.Bind, h stdlib.Helpers) {
	bind("errors", map[string]runtime.Value{
		"New": h.Fn("errors.New", func(a []any) (any, error) { return errors.New(stdlib.Str(a[0])), nil }, errors.New),
		// sentinel vars ride GoValue boxes so `err == errors.ErrUnsupported`
		// and errors.Is against the chain see the real objects.
		"ErrUnsupported": &runtime.GoValue{V: errors.ErrUnsupported},
		"Join": &runtime.BuiltinFunc{Name: "errors.Join", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			var errs []error
			for _, x := range args {
				if err := hostbridge.HostErrOf(v, x); err != nil {
					errs = append(errs, err)
				}
			}
			return stdlib.ErrVal(errors.Join(errs...)), nil
		}},
		// Is/Unwrap/As take raw runtime args: h.fn's hostbridge.GoNative would flatten
		// a script error value to its printed string, losing the type the
		// chain walk needs. hostErrOf keeps the script value inside a
		// scriptError wrapper instead.
		"Is": &runtime.BuiltinFunc{Name: "errors.Is", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("errors.Is needs 2 args")
			}
			e0, e1 := hostbridge.HostErrOf(v, args[0]), hostbridge.HostErrOf(v, args[1])
			if e0 == nil || e1 == nil {
				return e0 == e1, nil
			}
			// script-side walk — host errors.Is's `==` compares error
			// pointers and only walks Unwrap() error, so it misses a
			// scriptError's canonical equality and its []error kids.
			// No `err == target` fast path here: gc only compares when
			// the target is comparable, which is errIs's own gate — a
			// pointer-identity shortcut would answer true on a same-box
			// uncomparable target where gc skips `==` entirely.
			return hostbridge.ErrIs(e0, e1), nil
		}},
		"Unwrap": &runtime.BuiltinFunc{Name: "errors.Unwrap", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("errors.Unwrap needs 1 arg")
			}
			return stdlib.ErrVal(errors.Unwrap(hostbridge.HostErrOf(v, args[0]))), nil
		}},
		// As walks the error tree the way gc's errors.As does — each
		// node's dynamic type, its own As(any) bool, then Unwrap() error
		// and Unwrap() []error children depth-first — and assigns the
		// first cause satisfying the target cell's declared element type.
		"As": &runtime.BuiltinFunc{Name: "errors.As", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("errors.As needs 2 args")
			}
			m, ok := v.(asCaller)
			if !ok {
				return nil, errNoAsCaller
			}
			err := hostbridge.HostErrOf(v, args[0])
			if err == nil {
				return false, nil
			}
			want := targetTyp(v, args[1])
			if msg := badPointer(args[1]); msg != "" {
				panic(&runtime.Panic{Value: msg})
			}
			// a cause of the target's type proves that type an error, so the
			// check waits until a cause's own As runs or nothing matched.
			checked := false
			check := func() {
				if !checked && !mayBeError(m, want) {
					panic(&runtime.Panic{Value: notError})
				}
				checked = true
			}
			sv, ok := hostbridge.FindAsTarget(m, err, want, args[1], check)
			if !ok {
				check()
				return false, nil
			}
			m.StorePointer(args[1], sv)
			return true, nil
		}},
		// AsType is the generic form of As: GenFn makes the bind
		// instantiable (`errors.AsType[*E](err)` → a plain builtin that
		// returns the first matching chain element with its bool). The
		// walk shares As's matching rule: an interface E accepts any
		// error, a concrete E matches the element's declared typedef.
		"AsType": &runtime.BuiltinFunc{Name: "errors.AsType", GenFn: func(v runtime.VMCaller, targs []runtime.Value, args []runtime.Value) (runtime.Value, error) {
			if len(targs) != 1 {
				return nil, fmt.Errorf("errors.AsType needs 1 type argument")
			}
			if len(args) != 1 {
				return nil, fmt.Errorf("errors.AsType needs 1 arg")
			}
			m, ok := v.(asCaller)
			if !ok {
				return nil, errNoAsCaller
			}
			want, _ := targs[0].(*runtime.TypeDef)
			// gc returns E's zero on a miss — a typed nil so a
			// pointer-receiver Error() on the result still runs.
			var zero runtime.Value = runtime.NIL
			if want != nil {
				zero = v.Zero(want)
			}
			// target stands in for errors.As's user cell: a node's own
			// As method writes its answer through this pointer.
			target := &runtime.Cell{Elem: zero}
			sv, ok := hostbridge.FindAsTarget(m, hostbridge.HostErrOf(v, args[0]), want, target, nil)
			if ok {
				return &runtime.Tuple{Elems: []runtime.Value{sv, true}}, nil
			}
			return &runtime.Tuple{Elems: []runtime.Value{zero, false}}, nil
		}},
	})
}

const (
	notPointer = "errors: target must be a non-nil pointer"
	notError   = "errors: *target must be interface or implement error"
)

// badPointer says why errors.As cannot store through target, "" when it
// can. A host pointer's pointee type is checked here too.
func badPointer(target runtime.Value) string {
	switch t := runtime.Unwrap(target).(type) {
	case nil, runtime.Nil, *runtime.IfaceNil:
		if runtime.BoxedNilTyp(target) == nil {
			return "errors: target cannot be nil"
		}
		return notPointer
	case *runtime.GoValue:
		nonNil, isErr := hostbridge.ErrPointer(t.V)
		if !nonNil {
			return notPointer
		}
		if !isErr {
			return notError
		}
	case *runtime.Cell, *runtime.IndexRef, *runtime.DerefRef:
	case *runtime.FieldRef:
		// a field of a host struct, whose type only reflect knows.
		if ft := hostbridge.HostFieldType(t); ft != nil && !hostbridge.HoldsError(ft) {
			return notError
		}
	default:
		if _, ok := runtime.Deref(t); !ok {
			return notPointer
		}
	}
	return ""
}

// mayBeError reports whether a target of type want can hold an error: want
// is an interface or implements error, or this cannot be told.
func mayBeError(v asCaller, want *runtime.TypeDef) bool {
	if want == nil {
		return true
	}
	if u, err := v.Underlying(want); err != nil || u == nil || u.Kind == runtime.KindInterface || u.IfaceBase {
		return true
	}
	if hostbridge.HostValueNotError(want) {
		return false
	}
	zero := v.Zero(want)
	if _, unsure := v.MethodSetOf(zero); unsure {
		return true
	}
	errTd, err := v.ResolveType(&runtime.TypeDef{}, ast.NewIdent("error"))
	return err != nil || errTd == nil || v.AssertsTo(zero, errTd)
}

// targetTyp is the declared type of the variable, field or element
// errors.As's target points at — what the stored cause's type has to
// match. Nil when it is unknown, which accepts any cause.
func targetTyp(v runtime.VMCaller, target runtime.Value) *runtime.TypeDef {
	switch r := target.(type) {
	case *runtime.Named:
		// a converted pointer (`(*B)(&a)`) has its own pointee type.
		if pt, err := v.Underlying(r.Typ); err == nil && pt != nil && pt.Kind == runtime.KindPointer {
			if et, err := v.ElemOf(pt); err == nil && et != nil {
				return et
			}
		}
		return targetTyp(v, r.V)
	case *runtime.DerefRef:
		if loc, ok := runtime.Deref(r.Ptr); ok {
			return targetTyp(v, loc)
		}
	case *runtime.FieldRef:
		if st, idx, ok := r.Find(); ok && st != nil && st.Def != nil {
			if fts, err := v.FieldTypes(st.Def); err == nil && idx < len(fts) {
				return fts[idx]
			}
		}
	case *runtime.IndexRef:
		if s := r.Slice(); s != nil && s.Typ != nil {
			if et, err := v.ElemOf(s.Typ); err == nil {
				return et
			}
		}
	case *runtime.Cell:
		if td := r.DeclaredTyp(); td != nil {
			return td
		}
		// an inferred variable (`p := &E{}`) has only its value's type.
		return v.TypeOf(r.Value())
	}
	return nil
}
