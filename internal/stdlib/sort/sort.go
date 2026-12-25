package sort

import (
	"fmt"
	gsort "sort"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/vm"
)

func Install(bind stdlib.Bind, h stdlib.Helpers) {
	bind("sort", stdlib.HostSliceBoundary(map[string]runtime.Value{
		"StringSlice":  stdlib.HostType("sort.StringSlice", func() any { return gsort.StringSlice{} }),
		"IntSlice":     stdlib.HostType("sort.IntSlice", func() any { return gsort.IntSlice{} }),
		"Float64Slice": stdlib.HostType("sort.Float64Slice", func() any { return gsort.Float64Slice{} }),
		"Ints":         stdlib.SortInPlace("sort.Ints"),
		"Float64s":     stdlib.SortInPlace("sort.Float64s"),
		"Strings":      stdlib.SortInPlace("sort.Strings"),
		"Interface":    &runtime.TypeDef{Name: "sort.Interface", Kind: runtime.KindInterface, MReqs: []string{"Len", "Less", "Swap"}},
		// a script value with Len/Less/Swap methods is adapted to a host
		// sort.Interface; see iface.go.
		"Sort":     ifaceFunc("sort.Sort", func(d gsort.Interface) runtime.Value { gsort.Sort(d); return runtime.NIL }),
		"Stable":   ifaceFunc("sort.Stable", func(d gsort.Interface) runtime.Value { gsort.Stable(d); return runtime.NIL }),
		"IsSorted": ifaceFunc("sort.IsSorted", func(d gsort.Interface) runtime.Value { return gsort.IsSorted(d) }),
		"Reverse":  reverse(),
		"Find":     find(),
		"Slice":    &runtime.BuiltinFunc{Name: "sort.Slice", Fn: stdlib.SortSlice},
		// the typed search/sorted wrappers marshal through WrapBind like
		// any other bound func.
		"SearchInts":        stdlib.WrapBind("sort.SearchInts", gsort.SearchInts),
		"SearchFloat64s":    stdlib.WrapBind("sort.SearchFloat64s", gsort.SearchFloat64s),
		"SearchStrings":     stdlib.WrapBind("sort.SearchStrings", gsort.SearchStrings),
		"IntsAreSorted":     stdlib.WrapBind("sort.IntsAreSorted", gsort.IntsAreSorted),
		"Float64sAreSorted": stdlib.WrapBind("sort.Float64sAreSorted", gsort.Float64sAreSorted),
		"StringsAreSorted":  stdlib.WrapBind("sort.StringsAreSorted", gsort.StringsAreSorted),
		"SliceIsSorted": &runtime.BuiltinFunc{Name: "sort.SliceIsSorted", SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if _, rv, isHost := vm.HostSliceOf(args[0]); isHost {
				// a boxed host slice: the less function reads it live
				for i := rv.Len() - 1; i > 0; i-- {
					r := hostbridge.CallOrPanic(v, args[1], []runtime.Value{int64(i), int64(i - 1)})
					if b, _ := r.(bool); b {
						return false, nil
					}
				}
				return true, nil
			}
			s, ok := stdlib.SliceOf(args[0])
			if !ok {
				if stdlib.NilSliceArg(args[0]) {
					return true, nil // a nil slice is sorted
				}
				return nil, fmt.Errorf("sort.SliceIsSorted: first arg must be a slice")
			}
			less := args[1]
			for i := int(s.Len()) - 1; i > 0; i-- {
				r := hostbridge.CallOrPanic(v, less, []runtime.Value{int64(i), int64(i - 1)})
				if b, _ := r.(bool); b {
					return false, nil
				}
			}
			return true, nil
		}},
		"Search": &runtime.BuiltinFunc{Name: "sort.Search", SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			n := stdlib.Int64Of(hostbridge.GoNative(args[0]))
			f := args[1]
			i, j := int64(0), n
			for i < j {
				m := int64(uint64(i+j) >> 1)
				r := hostbridge.CallOrPanic(v, f, []runtime.Value{m})
				if b, _ := r.(bool); b {
					j = m
				} else {
					i = m + 1
				}
			}
			return i, nil
		}},
		"SliceStable": &runtime.BuiltinFunc{Name: "sort.SliceStable", SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if stdlib.HostSortSlice(v, args[0], args[1], true) {
				return runtime.NIL, nil // a boxed host slice (net.IP)
			}
			s, ok := stdlib.SliceOf(args[0])
			if !ok {
				if stdlib.NilSliceArg(args[0]) {
					return runtime.NIL, nil // sorting a nil slice is a no-op in Go
				}
				return nil, fmt.Errorf("sort.SliceStable: first arg must be a slice")
			}
			lf := stdlib.IndexLessFunc(v, args[1])
			if bs, ok := s.Bytes(); ok {
				gsort.SliceStable(bs, lf)
			} else {
				gsort.SliceStable(s.Elems(), lf)
			}
			return runtime.NIL, nil
		}},
	}, stdlib.SortHostUse, nil))
}
