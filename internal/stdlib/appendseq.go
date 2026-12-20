package stdlib

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
)

func slicesAppendSeq() *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: "slices.AppendSeq", SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("slices.AppendSeq needs 2 args, got %d", len(args))
		}
		s, st, _, ok := SeqSliceArg(vc, args[0])
		if !ok {
			return nil, fmt.Errorf("slices.AppendSeq: first arg must be a slice")
		}
		el, err := SeqElems(vc, args[1])
		if err != nil {
			return nil, fmt.Errorf("slices.AppendSeq: %w", err)
		}
		if len(el) == 0 {
			return args[0], nil
		}
		if s != nil {
			if bs, ok := s.Bytes(); ok {
				add := make([]byte, len(el))
				for i, e := range el {
					b, ok := runtime.ByteOf(e)
					if !ok {
						return nil, fmt.Errorf("slices.AppendSeq: element %d is not a byte", i)
					}
					add[i] = b
				}
				return RetagSlice(args[0], AppendBytes(bs, add, st, true)), nil
			}
		}
		// AppendSeq is append over a seq: the result shares the
		// backing while spare capacity suffices, and a grown array
		// copies every moved element (gc's growslice memcpy). The
		// appended elements are copied in either case — gc stores
		// element copies, not references to the yielded values.
		var base []runtime.Value
		if s != nil && !s.Virtual() {
			base = s.Elems()
		} else {
			for i, n := 0, SliceLen(s); i < n; i++ {
				base = append(base, SliceElemAt(s, i))
			}
		}
		add := make([]runtime.Value, len(el))
		for i, e := range el {
			add[i] = runtime.Copy(e)
		}
		grown := append(base, add...)
		if cap(grown) > cap(base) {
			for i := range base {
				grown[i] = vc.Copy(grown[i])
			}
			FillHoles(vc, st, grown[len(grown):cap(grown)])
		}
		return RetagSlice(args[0], runtime.NewSlice(grown, st)), nil
	}}
}
