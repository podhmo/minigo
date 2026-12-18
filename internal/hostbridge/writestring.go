package hostbridge

import "github.com/podhmo/minigo/internal/runtime"

// HasWriteString reports whether v satisfies io.StringWriter's exact
// script-side signature. Name-only method probes cannot tell it from a
// different method that happens to be called WriteString; conversion
// through the script interface type decides. A nil embedded provider
// still satisfies the static interface and must fail on invocation.
func HasWriteString(vc runtime.MemberCaller, v runtime.Value) bool {
	full, ok := vc.(runtime.VMCaller)
	if !ok {
		return runtime.HasIfaceMethod(vc, v, "WriteString")
	}
	if from := full.TypeOf(v); from != nil {
		if td, err := full.ResolveType(from, writeStringIfaceExpr); err == nil {
			_, err = full.Convert(td, v)
			return err == nil
		}
	}
	return false
}
