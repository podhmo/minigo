package sort

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// searchFunc binds one of SearchInts, SearchFloat64s and SearchStrings.
// It probes the script slice in place, because marshaling the slice for
// host costs the whole length on every O(log n) search. T is the element
// type's script form. Arguments of any other shape (a nil slice, an
// element that is not a plain T) go through host's ordinary binding.
func searchFunc[T int64 | float64 | string](name string, host any) *runtime.BuiltinFunc {
	bf := stdlib.WrapBind(name, host)
	marshaled := bf.Fn
	bf.WrapsTarget = false
	bf.Fn = func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) == 2 {
			if s, ok := stdlib.SliceOf(args[0]); ok {
				if x, ok := hostbridge.ConstNative(runtime.Unwrap(args[1])).(T); ok {
					if i, ok := searchSlice(s, x); ok {
						return i, nil
					}
				}
			}
		}
		return marshaled(vc, args)
	}
	return bf
}

// searchSlice is sort.Search over s with sort's own a[i] >= x predicate,
// so an unsorted slice or a NaN lands on the same index as in Go. ok is
// false when a probed element is not a T.
func searchSlice[T int64 | float64 | string](s *runtime.Slice, x T) (index int64, ok bool) {
	i, j := int64(0), s.Len()
	for i < j {
		m := int64(uint64(i+j) >> 1)
		e, ok := runtime.Unwrap(s.Elem(m)).(T)
		if !ok {
			return 0, false
		}
		if e >= x {
			j = m
		} else {
			i = m + 1
		}
	}
	return i, true
}
