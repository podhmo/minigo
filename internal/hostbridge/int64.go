package hostbridge

import (
	"go/constant"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// Int64Of reads a builtin argument's int64 value after constant and
// box unwrapping — the helper make(len)/append/clear positions share.
func Int64Of(v any) int64 {
	switch x := v.(type) {
	case *runtime.Named:
		return Int64Of(x.V)
	case *runtime.Cell:
		return Int64Of(x.Value())
	case *runtime.UConst:
		if !x.Wrap {
			if i, ok := constant.Int64Val(constant.ToInt(x.V)); ok {
				return i
			}
		}
		return Int64Of(MustNativeConst(x))
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case uint64:
		return int64(x)
	case uint, uint8, uint16, uint32, uintptr:
		return int64(reflect.ValueOf(x).Uint())
	case *runtime.GoValue:
		return Int64Of(x.V)
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return int64(rv.Uint())
	}
	return 0
}
