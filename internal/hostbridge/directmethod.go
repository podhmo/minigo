package hostbridge

import (
	"go/constant"
	"reflect"

	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
)

// A DirectCall calls a host method on recv without reflect. ok is false when
// the arguments need the checks and conversions of [Marshal.CallReflectFunc].
type DirectCall func(recv any, args []runtime.Value) (res runtime.Value, ok bool)

// DirectMethod returns a direct caller for m when it is an accessor of the
// reflect mirrors with one of the signatures listed here, and nil otherwise.
// Such a method runs no script code and takes no script value, so the call
// needs no projection scope and no write-back either.
func DirectMethod(m *reflect.Method) DirectCall {
	switch m.Type.In(0) {
	case reflect.TypeFor[*minireflect.RValue](), reflect.TypeFor[*minireflect.RType]():
	default:
		return nil
	}
	switch fn := m.Func.Interface().(type) {
	case func(*minireflect.RValue) bool:
		return direct0(fn)
	case func(*minireflect.RValue) int:
		return direct0(fn)
	case func(*minireflect.RValue) int64:
		return direct0(fn)
	case func(*minireflect.RValue) uint64:
		return direct0(fn)
	case func(*minireflect.RValue) float64:
		return direct0(fn)
	case func(*minireflect.RValue) string:
		return direct0(fn)
	case func(*minireflect.RValue) any:
		return direct0(fn)
	case func(*minireflect.RValue) reflect.Kind:
		return direct0(fn)
	case func(*minireflect.RValue) *minireflect.RType:
		return direct0(fn)
	case func(*minireflect.RValue) *minireflect.RValue:
		return direct0(fn)
	case func(*minireflect.RValue, int) *minireflect.RValue:
		return directInt(fn)
	case func(*minireflect.RType) bool:
		return direct0(fn)
	case func(*minireflect.RType) int:
		return direct0(fn)
	case func(*minireflect.RType) string:
		return direct0(fn)
	case func(*minireflect.RType) reflect.Kind:
		return direct0(fn)
	case func(*minireflect.RType) *minireflect.RType:
		return direct0(fn)
	case func(*minireflect.RType, int) *minireflect.RType:
		return directInt(fn)
	}
	return nil
}

func direct0[T, R any](fn func(T) R) DirectCall {
	return func(recv any, args []runtime.Value) (runtime.Value, bool) {
		r, ok := recv.(T)
		if !ok || len(args) != 0 {
			return nil, false
		}
		return directResult(fn(r)), true
	}
}

func directInt[T, R any](fn func(T, int) R) DirectCall {
	return func(recv any, args []runtime.Value) (runtime.Value, bool) {
		r, ok := recv.(T)
		if !ok || len(args) != 1 {
			return nil, false
		}
		switch a := args[0].(type) {
		case int64:
			return directResult(fn(r, int(a))), true
		case *runtime.UConst:
			if a.Wrap || a.V.Kind() != constant.Int {
				return nil, false
			}
			if n, exact := constant.Int64Val(a.V); exact {
				return directResult(fn(r, int(n))), true
			}
		}
		return nil, false
	}
}

// directResult converts a result as [Marshal.CallReflectFunc] does.
func directResult[R any](r R) runtime.Value {
	switch x := any(&r).(type) {
	case *bool:
		return *x
	case *int:
		return int64(*x)
	}
	return GoSlotValueOf(reflect.ValueOf(&r).Elem())
}
