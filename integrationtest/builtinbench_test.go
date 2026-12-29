package integrationtest

import (
	"context"
	"testing"

	"github.com/podhmo/minigo"
)

// BenchmarkBuiltinCallShapes separates the fixed call setup of leaf
// builtins (len/append) from a callback-capable stdlib builtin. The
// script loop keeps the builtin boundary hot instead of measuring one
// engine/package load per iteration.
func BenchmarkBuiltinCallShapes(b *testing.B) {
	ctx := context.Background()
	for _, fn := range []string{"LenCalls", "AppendCalls", "AppendConstCalls", "AppendMultiCalls", "AppendSpreadCalls", "AppendLargeSpreadCalls", "AppendNamedSliceCalls", "CallbackCalls"} {
		b.Run(fn, func(b *testing.B) {
			e := minigo.NewEngine("..")
			if _, err := e.Run(ctx, "../testdata/builtinbench", fn); err != nil {
				b.Fatalf("Run(%s): %v", fn, err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := e.Run(ctx, "../testdata/builtinbench", fn); err != nil {
					b.Fatalf("Run(%s): %v", fn, err)
				}
			}
		})
	}
}
