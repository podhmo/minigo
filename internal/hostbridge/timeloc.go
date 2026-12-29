package hostbridge

import (
	"reflect"
	"time"
	"unsafe"
)

// TimeIn is t in loc like t.In(loc), but it keeps the monotonic clock reading
// that t may have, as time.Now does for time.Local.
func TimeIn(t time.Time, loc *time.Location) time.Time {
	if loc == nil || loc == time.UTC {
		loc = nil // how a Time spells UTC
	}
	*(**time.Location)(unsafe.Pointer(reflect.ValueOf(&t).Elem().FieldByName("loc").UnsafeAddr())) = loc
	return t
}
