package stdlib

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
)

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
