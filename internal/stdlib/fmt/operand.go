package stdfmt

import (
	"fmt"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// Operand returns the host value that host fmt formats as Go formats x.
// The verbs %T and %p need [Sprintf].
func Operand(c runtime.MemberCaller, x runtime.Value) any { return fmtArg(c, x) }

// Sprintf is fmt.Sprintf for a mix of script values, given as
// [runtime.Value]s, and host values.
func Sprintf(c runtime.MemberCaller, format string, args []any) string {
	a, flat := []any{format}, []runtime.Value{format}
	for _, x := range args {
		switch x.(type) {
		case *runtime.Struct, *runtime.Named, *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.Slice, *runtime.Map:
			a, flat = append(a, fmtArg(c, x)), append(flat, x)
		default:
			a, flat = append(a, x), append(flat, hostbridge.GoSlotValueOf(hostbridge.RVOf(x)))
		}
	}
	format, a, _ = rewriteTypeVerbs(format, a, flat, 0, c)
	return fmt.Sprintf(format, a...)
}
