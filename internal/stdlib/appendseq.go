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
		s, st, et, ok := SeqSliceArg(vc, args[0])
		if !ok {
			return nil, fmt.Errorf("slices.AppendSeq: first arg must be a slice")
		}
		var bs []byte
		compact := runtime.ByteTyp(et)
		if s != nil {
			bs, compact = s.Bytes()
		}
		if compact {
			out, n, err := appendCompactSeq(vc, args[1], bs, st)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				return args[0], nil
			}
			return RetagSlice(args[0], out), nil
		}
		el, err := SeqElems(vc, args[1])
		if err != nil {
			return nil, fmt.Errorf("slices.AppendSeq: %w", err)
		}
		if len(el) == 0 {
			return args[0], nil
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

func appendCompactSeq(vc runtime.VMCaller, seq runtime.Value, bs []byte, st *runtime.TypeDef) (*runtime.Slice, int, error) {
	cur := bs
	count := 0
	var elemErr error
	var one [1]byte
	take := func(ya []runtime.Value) {
		for _, e := range ya {
			if elemErr != nil {
				return
			}
			b, ok := runtime.ByteOf(e)
			if !ok {
				elemErr = fmt.Errorf("slices.AppendSeq: element %d is not a byte", count)
				return
			}
			one[0] = b
			next := runtime.AppendByteSlice(cur, one[:], st, false)
			cur, _ = next.Bytes()
			count++
		}
	}
	if sq, ok := SliceOf(seq); ok {
		for i, n := 0, SliceLen(sq); i < n && elemErr == nil; i++ {
			take([]runtime.Value{SliceElemAt(sq, i)})
		}
	} else if err := DriveSeq(vc, seq, take); err != nil {
		return nil, 0, err
	}
	if elemErr != nil {
		return nil, 0, elemErr
	}
	return runtime.NewByteSlice(cur, st), count, nil
}
