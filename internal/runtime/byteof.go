package runtime

import (
	"go/constant"
	"reflect"
)

// ByteOf converts a byte-family element value to its byte. ok is false
// when the value is not an in-range integer.
func ByteOf(v Value) (byte, bool) {
	var n int64
	switch x := Unwrap(v).(type) {
	case int64:
		n = x
	case *UConst:
		if x.V.Kind() != constant.Int {
			return 0, false
		}
		if x.Wrap || len(x.WrapOps) != 0 {
			iv, ok := WrapReplayAtKind(x, reflect.Uint8)
			if !ok {
				return 0, false
			}
			return byte(iv), true
		}
		iv, ok := constant.Int64Val(x.V)
		if !ok {
			return 0, false
		}
		n = iv
	default:
		return 0, false
	}
	if n < 0 || n > 255 {
		return 0, false
	}
	return byte(n), true
}
