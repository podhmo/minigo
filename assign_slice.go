package minigo

import (
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// assignCompactBytes copies a compact byte backing into a host uint8
// slice destination without materializing one runtime value per byte.
func assignCompactBytes(dst, out reflect.Value, x *runtime.Slice) bool {
	bs, ok := x.Bytes()
	if !ok || dst.Type().Elem() != reflect.TypeFor[byte]() {
		return false
	}
	reflect.Copy(out, reflect.ValueOf(bs))
	dst.Set(out)
	return true
}
