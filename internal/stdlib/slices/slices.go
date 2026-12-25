package slices

import (
	stdbytes "bytes"
	"fmt"
	"math"
	gslices "slices"
	gsort "sort"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

func sliceBytesOf(s *runtime.Slice) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	return s.Bytes()
}

func scriptCompactBytes(v runtime.Value) ([]byte, bool) {
	if s, ok := stdlib.SliceOf(v); ok {
		return s.Bytes()
	}
	return nil, false
}

type sliceEdit struct {
	s         *runtime.Slice
	typ       *runtime.TypeDef
	elems     []runtime.Value
	base      []byte
	elemBytes []byte
	compact   bool
}

func sliceEditOperands(vc runtime.VMCaller, name string, args []runtime.Value, firstElem int) (*sliceEdit, error) {
	s, err := stdlib.SliceParam(name, args[0])
	if err != nil {
		return nil, err
	}
	typ := stdlib.SliceParamTyp(s, args[0])
	vs, err := stdlib.ElemOperands(vc, name, typ, args[firstElem:])
	if err != nil {
		return nil, err
	}
	base, elemBytes, compact, err := compactSliceOperands(name, s, vs)
	if err != nil {
		return nil, err
	}
	return &sliceEdit{s: s, typ: typ, elems: vs, base: base, elemBytes: elemBytes, compact: compact}, nil
}

func compactSliceOperands(name string, s *runtime.Slice, vs []runtime.Value) (base, elems []byte, compact bool, err error) {
	base, compact = sliceBytesOf(s)
	if !compact {
		return nil, nil, false, nil
	}
	elems, err = byteOperands(name, vs)
	return base, elems, true, err
}

func byteOperands(name string, vs []runtime.Value) ([]byte, error) {
	out := make([]byte, len(vs))
	for i, e := range vs {
		b, ok := runtime.ByteOf(e)
		if !ok {
			return nil, fmt.Errorf("%s: element %d is not a byte", name, i)
		}
		out[i] = b
	}
	return out, nil
}

func twoArgSlice(name string, args []runtime.Value) (*runtime.Slice, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s needs 2 args, got %d", name, len(args))
	}
	return stdlib.SliceParam(name, args[0])
}

func slicePair(name string, args []runtime.Value) (a, b *runtime.Slice, err error) {
	a, err = stdlib.SliceParam(name, args[0])
	if err != nil {
		return nil, nil, err
	}
	b, err = stdlib.SliceParam(name, args[1])
	if err != nil {
		return nil, nil, err
	}
	return a, b, nil
}

func Install(bind stdlib.Bind, h stdlib.Helpers, typedSeq func(*runtime.BuiltinFunc, ...*runtime.TypeDef) runtime.Value) {
	bind("slices", stdlib.GenericFns(stdlib.HostSliceBoundary(stdlib.SlicesSeqHelpers(typedSeq, map[string]runtime.Value{
		"Sort": stdlib.SortInPlace("slices.Sort"),
		"Contains": &runtime.BuiltinFunc{Name: "slices.Contains", KeepConstArgs: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			i, err := stdlib.SliceIndexScript(vc, "slices.Contains", args)
			return i >= 0, err
		}},
		"Index": &runtime.BuiltinFunc{Name: "slices.Index", KeepConstArgs: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			i, err := stdlib.SliceIndexScript(vc, "slices.Index", args)
			return int64(i), err
		}},
		"Clone": &runtime.BuiltinFunc{Name: "slices.Clone", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("slices.Clone needs 1 arg")
			}
			switch s := args[0].(type) {
			case *runtime.TypedNil:
				// Clone(nil) is the same typed nil — a host Clone on a nil
				// []any would surface an empty non-nil slice.
				return s, nil
			case *runtime.Slice:
				// keep the declared slice type: a clone boxed as []any loses
				// `[]string` and `sort.Strings(c)` traps on the reuse.
				if bs, ok := s.Bytes(); ok {
					return runtime.NewByteSlice(runtime.CloneBytes(bs), s.Typ), nil
				}
				return runtime.NewSlice(stdlib.CloneElems(s.Elems()), s.Typ), nil
			case *runtime.Named:
				if _, ok := s.V.(*runtime.TypedNil); ok {
					return s, nil
				}
				if sl, ok := s.V.(*runtime.Slice); ok {
					if bs, ok := sl.Bytes(); ok {
						return runtime.Tag(s.Typ, runtime.NewByteSlice(runtime.CloneBytes(bs), sl.Typ)), nil
					}
					return runtime.Tag(s.Typ, runtime.NewSlice(stdlib.CloneElems(sl.Elems()), sl.Typ)), nil
				}
			}
			return nil, fmt.Errorf("slices.Clone: arg must be a slice")
		}},
		"Concat": slicesConcat(),
		"Equal": &runtime.BuiltinFunc{Name: "slices.Equal", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("slices.Equal needs 2 args, got %d", len(args))
			}
			xs, xt, okx := stdlib.ScriptSliceArg(vc, args[0])
			ys, yt, oky := stdlib.ScriptSliceArg(vc, args[1])
			if !okx || !oky {
				return gslices.Equal(stdlib.AnySlice(hostbridge.GoNative(args[0])), stdlib.AnySlice(hostbridge.GoNative(args[1]))), nil
			}
			if xt == nil {
				xt = yt
			}
			if len(xs) != len(ys) {
				return false, nil
			}
			if xb, xok := scriptCompactBytes(args[0]); xok {
				if yb, yok := scriptCompactBytes(args[1]); yok {
					return stdbytes.Equal(xb, yb), nil
				}
			}
			for i := range xs {
				if !vc.Equal(xt, xs[i], ys[i]) {
					return false, nil
				}
			}
			return true, nil
		}},
		"IsSorted": &runtime.BuiltinFunc{Name: "slices.IsSorted", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("slices.IsSorted needs 1 arg, got %d", len(args))
			}
			el := stdlib.ScriptElems(args[0])
			return gsort.SliceIsSorted(el, func(i, j int) bool { return stdlib.LessScript(el[i], el[j]) }), nil
		}},
		"DeleteFunc": &runtime.BuiltinFunc{Name: "slices.DeleteFunc", SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("slices.DeleteFunc needs 2 args")
			}
			s, ok := stdlib.SliceOf(args[0])
			if !ok {
				if stdlib.Nilish(args[0]) {
					return args[0], nil // deleting from nil yields nil
				}
				return nil, fmt.Errorf("slices.DeleteFunc: arg must be a slice")
			}
			var out []runtime.Value
			for i, n := 0, stdlib.SliceLen(s); i < n; i++ {
				el := stdlib.SliceElemAt(s, i)
				r, err := vc.Call(args[1], []runtime.Value{el})
				if err != nil {
					return nil, err
				}
				if drop, _ := r.(bool); !drop {
					out = append(out, el)
				}
			}
			return stdlib.PackSlice(vc, s, out), nil
		}},
		"Compact": &runtime.BuiltinFunc{Name: "slices.Compact", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("slices.Compact needs 1 arg")
			}
			s, ok := stdlib.SliceOf(args[0])
			if !ok {
				if stdlib.Nilish(args[0]) {
					return args[0], nil
				}
				return nil, fmt.Errorf("slices.Compact: arg must be a slice")
			}
			_, et, _ := stdlib.ScriptSliceArg(vc, args[0])
			var out []runtime.Value
			for i, el := range s.Elems() {
				if i > 0 && vc.Equal(et, out[len(out)-1], el) {
					continue
				}
				out = append(out, el)
			}
			return stdlib.PackSlice(vc, s, out), nil
		}},
		"Repeat": slicesRepeat(),
		"Grow": &runtime.BuiltinFunc{Name: "slices.Grow", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("slices.Grow needs 2 args")
			}
			n := stdlib.Int64Of(args[1])
			if n < 0 {
				panic(&runtime.Panic{Value: "cannot be negative"})
			}
			// log/slog's Record.AddAttrs grows its overflow slice on
			// every LogAttrs call; a nil slice is still nil at n == 0.
			var td *runtime.TypeDef
			var elems []runtime.Value
			switch s := runtime.Unwrap(args[0]).(type) {
			case *runtime.Slice:
				if bs, ok := s.Bytes(); ok {
					if int64(cap(bs)-len(bs)) >= n {
						return args[0], nil
					}
					full := bs[:cap(bs)]
					newLen := len(bs) + int(n)
					grown := make([]byte, newLen, runtime.GrowSliceCap(newLen, len(full), cap(full), 1, true, true))
					copy(grown, full)
					return stdlib.RetagSlice(args[0], runtime.NewByteSlice(grown[:len(bs)], s.Typ)), nil
				}
				if s.Virtual() || int64(cap(s.Elems())-len(s.Elems())) >= n {
					return args[0], nil
				}
				td, elems = s.Typ, s.Elems()
			case *runtime.TypedNil:
				if n == 0 {
					return args[0], nil
				}
				td = s.Typ
			default:
				return nil, fmt.Errorf("slices.Grow: arg must be a slice")
			}
			// gc grows through append — `append(s[:cap(s)],
			// make([]E, n-(cap-len))...)[:len(s)]` — so the new cap
			// follows append's growth rule (cap(Grow(make([]int, 5),
			// 1)) is 10), the same host append the append builtin
			// uses. The old spare keeps its contents; the fresh spare
			// holds zeros, as growslice clears it.
			full := elems[:cap(elems)]
			// Grow goes through the plain growslice path — never the
			// 32-byte stack buffer an individual-element append can take.
			var es uintptr = 16
			var noscan bool
			if td != nil {
				h := minireflect.CallerHooks(vc)
				if e, err := vc.ElemOf(td); err == nil && e != nil {
					if sz := minireflect.SizeOf(h, e); sz > 0 {
						es = sz
						noscan = !minireflect.HasPointers(h, e)
					}
				}
			}
			newLen := len(elems) + int(n)
			grown := make([]runtime.Value, newLen,
				runtime.GrowSliceCap(newLen, len(full), cap(full), es, noscan, true))
			copy(grown, full)
			// the grown array copies the live elements (gc's growslice
			// memcpy): without it a struct element aliases the old
			// backing, the same bug append's growth had.
			for i := 0; i < len(elems); i++ {
				grown[i] = vc.Copy(grown[i])
			}
			zero := vc.ElemZero(td)
			if runtime.IsZeroSizeValue(zero) {
				grown = grown[:len(grown):len(grown)]
			}
			for i, all := len(full), grown[:cap(grown)]; i < len(all); i++ {
				all[i] = runtime.Copy(zero)
			}
			return stdlib.RetagSlice(args[0], runtime.NewSlice(grown[:len(elems)], td)), nil
		}},
		"Clip": &runtime.BuiltinFunc{Name: "slices.Clip", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("slices.Clip needs 1 arg")
			}
			// s[:len(s):len(s)] — the clipped header shares the
			// backing array, so a later append reallocates instead of
			// writing into the original's spare capacity.
			switch s := runtime.Unwrap(args[0]).(type) {
			case *runtime.Slice:
				if bs, ok := s.Bytes(); ok {
					clipped := bs[:len(bs):len(bs)]
					return stdlib.RetagSlice(args[0], runtime.NewByteSlice(clipped, s.Typ)), nil
				}
				if s.Virtual() {
					return stdlib.RetagSlice(args[0], s.Reslice(0, s.Len(), s.Len(), s.Typ, true)), nil
				}
				return stdlib.RetagSlice(args[0], runtime.NewSlice(s.Elems()[:len(s.Elems()):len(s.Elems())], s.Typ)), nil
			case *runtime.TypedNil:
				return args[0], nil
			}
			return nil, fmt.Errorf("slices.Clip: arg must be a slice")
		}},
		"SortFunc":         stdlib.SortByCmpFunc("slices.SortFunc"),
		"SortStableFunc":   stdlib.SortByCmpFunc("slices.SortStableFunc"),
		"BinarySearch":     slicesBinarySearch(false),
		"BinarySearchFunc": slicesBinarySearch(true),
		"EqualFunc":        slicesEqualFunc(),
		"IndexFunc":        slicesIndexFunc(),
		"ContainsFunc": &runtime.BuiltinFunc{Name: "slices.ContainsFunc", SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("slices.ContainsFunc needs 2 args, got %d", len(args))
			}
			s, err := stdlib.SliceParam("slices.ContainsFunc", args[0])
			if err != nil {
				return nil, err
			}
			for i, n := 0, stdlib.SliceLen(s); i < n; i++ {
				if hostbridge.CallBool(vc, args[1], stdlib.SliceElemAt(s, i)) {
					return true, nil
				}
			}
			return false, nil
		}},
		"Compare":      slicesCompare("slices.Compare", false),
		"CompareFunc":  slicesCompare("slices.CompareFunc", true),
		"IsSortedFunc": slicesIsSortedFunc(),
		"MaxFunc":      slicesExtremeFunc("slices.MaxFunc", func(c int64) bool { return c > 0 }),
		"MinFunc":      slicesExtremeFunc("slices.MinFunc", func(c int64) bool { return c < 0 }),
		"CompactFunc":  stdlib.SlicesCompactFunc(),
		"Replace":      slicesReplace(),
		"Max": &runtime.BuiltinFunc{Name: "slices.Max", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			// gc propagates a NaN element and prefers +0 over -0; a
			// NaN best is final — nothing ranks past it.
			return stdlib.SliceExtreme(vc, "slices.Max", args, func(best, x runtime.Value) bool {
				return stdlib.NumNaNOf(x) || (!stdlib.NumNaNOf(best) && stdlib.LessScript(best, x)) || (stdlib.PosZeroOf(x) && stdlib.NegZeroOf(best))
			})
		}},
		"Min": &runtime.BuiltinFunc{Name: "slices.Min", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return stdlib.SliceExtreme(vc, "slices.Min", args, func(best, x runtime.Value) bool {
				return stdlib.NumNaNOf(x) || (!stdlib.NumNaNOf(best) && stdlib.LessScript(x, best)) || (stdlib.NegZeroOf(x) && stdlib.PosZeroOf(best))
			})
		}},
		"Reverse": slicesReverse(),
		"Insert":  slicesInsert(),
		"Delete":  slicesDelete(),
	}), stdlib.SlicesHostUse, &stdlib.FirstSliceRead)))
}

// slicesCompare is gslices.Compare (elements ordered with cmp.Compare)
// and gslices.CompareFunc (elements ordered by the script callback): the
// first non-zero element comparison decides, then the shorter slice is
// less. Either slice may be nil.
func slicesCompare(name string, withFunc bool) *runtime.BuiltinFunc {
	want := 2
	if withFunc {
		want = 3
	}
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: withFunc, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != want {
			return nil, fmt.Errorf("%s needs %d args, got %d", name, want, len(args))
		}
		s1, s2, err := slicePair(name, args)
		if err != nil {
			return nil, err
		}
		nx, ny := stdlib.SliceLen(s1), stdlib.SliceLen(s2)
		for i := 0; i < nx; i++ {
			if i >= ny {
				return int64(1), nil
			}
			v1, v2 := stdlib.SliceElemAt(s1, i), stdlib.SliceElemAt(s2, i)
			c := int64(0)
			if withFunc {
				c = stdlib.CallInt(vc, args[2], v1, v2)
			} else {
				c = stdlib.CmpScript(v1, v2)
			}
			if c != 0 {
				return c, nil
			}
		}
		if nx < ny {
			return int64(-1), nil
		}
		return int64(0), nil
	}}
}

// slicesIsSortedFunc is gslices.IsSortedFunc: cmp(x[i], x[i-1]) < 0 for
// any i, probed from the end like Go does.
func slicesIsSortedFunc() *runtime.BuiltinFunc {
	const name = "slices.IsSortedFunc"
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		s, err := twoArgSlice(name, args)
		if err != nil {
			return nil, err
		}
		n := stdlib.SliceLen(s)
		for i := n - 1; i > 0; i-- {
			if stdlib.CallInt(vc, args[1], stdlib.SliceElemAt(s, i), stdlib.SliceElemAt(s, i-1)) < 0 {
				return false, nil
			}
		}
		return true, nil
	}}
}

// slicesExtremeFunc is gslices.MaxFunc/MinFunc: the first element wins
// until a later one compares better against it (cmp(x[i], best) passes
// the better test). An empty slice panics like Go.
func slicesExtremeFunc(name string, better func(c int64) bool) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		s, err := twoArgSlice(name, args)
		if err != nil {
			return nil, err
		}
		n := stdlib.SliceLen(s)
		if n == 0 {
			panic(stdlib.EmptyListPanic(name))
		}
		best := stdlib.SliceElemAt(s, 0)
		for i := 1; i < n; i++ {
			el := stdlib.SliceElemAt(s, i)
			if better(stdlib.CallInt(vc, args[1], el, best)) {
				best = el
			}
		}
		return best, nil
	}}
}

// slicesCompactFunc is gslices.CompactFunc: an element is dropped when
// eq(x[i], x[i-1]) holds against the ORIGINAL neighbour, so a
// non-transitive eq behaves as it does in Go. The kept elements move to
// the front of the backing array and the vacated tail is zeroed, like
// gslices.DeleteFunc here.

// slicesReplace is gslices.Replace(s, i, j, v...): Go's own algorithm
// runs over the script slice's backing array (so spare capacity is
// reused and an overlapping v is handled as in Go), and the cleared
// tail is zeroed to the element type's zero value instead of a hole.
func slicesReplace() *runtime.BuiltinFunc {
	const name = "slices.Replace"
	return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 3 {
			return nil, fmt.Errorf("%s(slice, i, j, elems...) needs at least 3 args, got %d", name, len(args))
		}
		edit, err := sliceEditOperands(vc, name, args, 3)
		if err != nil {
			return nil, err
		}
		s, typ, vs := edit.s, edit.typ, edit.elems
		bs, vsb, compact := edit.base, edit.elemBytes, edit.compact
		if compact {
			out := gslices.Replace(bs, stdlib.IntOf(args[1]), stdlib.IntOf(args[2]), vsb...)
			return stdlib.RetagSlice(args[0], runtime.NewByteSlice(out, typ)), nil
		}
		// a bounds failure panics in the host exactly as it would in Go
		// (the backing array has the script slice's len and cap); the
		// VM wraps it as the runtime.boundsError the script recovers.
		base := stdlib.SliceElems(s)
		out := gslices.Replace(base, int(stdlib.IntOf(args[1])), int(stdlib.IntOf(args[2])), vs...)
		if s == nil && len(out) == 0 {
			return args[0], nil // nothing to put in a nil slice: it stays nil
		}
		// a shrunk result shares the backing array; Go cleared the
		// vacated slots with a hole, the script's slot holds the zero.
		if len(out) < len(base) {
			stdlib.FillHoles(vc, typ, base[len(out):])
		}
		return stdlib.RetagSlice(args[0], runtime.NewSlice(out, typ)), nil
	}}
}

// slicesIndexFunc is gslices.IndexFunc: the first index whose element
// satisfies the predicate, -1 for none or for a nil slice.
func slicesIndexFunc() *runtime.BuiltinFunc {
	const name = "slices.IndexFunc"
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%s needs 2 args, got %d", name, len(args))
		}
		s, err := stdlib.SliceParam(name, args[0])
		if err != nil {
			return nil, err
		}
		for i, n := 0, stdlib.SliceLen(s); i < n; i++ {
			if hostbridge.CallBool(vc, args[1], stdlib.SliceElemAt(s, i)) {
				return int64(i), nil
			}
		}
		return int64(-1), nil
	}}
}

// slicesEqualFunc is gslices.EqualFunc: equal lengths and eq true for
// every pair, probed in order. Either slice may be nil — a nil slice
// equals an empty one.
func slicesEqualFunc() *runtime.BuiltinFunc {
	const name = "slices.EqualFunc"
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("%s needs 3 args, got %d", name, len(args))
		}
		s1, s2, err := slicePair(name, args)
		if err != nil {
			return nil, err
		}
		nx, ny := stdlib.SliceLen(s1), stdlib.SliceLen(s2)
		if nx != ny {
			return false, nil
		}
		for i := 0; i < nx; i++ {
			if !hostbridge.CallBool(vc, args[2], stdlib.SliceElemAt(s1, i), stdlib.SliceElemAt(s2, i)) {
				return false, nil
			}
		}
		return true, nil
	}}
}

// slicesBinarySearch is gslices.BinarySearch (elements ordered with
// cmp.Compare) and gslices.BinarySearchFunc (ordered by the script cmp
// callback, called as cmp(element, target)): the insertion index and
// whether the target is there. A nil slice yields (0, false).
func slicesBinarySearch(withFunc bool) *runtime.BuiltinFunc {
	name, want := "slices.BinarySearch", 2
	if withFunc {
		name, want = "slices.BinarySearchFunc", 3
	}
	return &runtime.BuiltinFunc{Name: name, SyncCallbacks: withFunc, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != want {
			return nil, fmt.Errorf("%s needs %d args, got %d", name, want, len(args))
		}
		s, err := stdlib.SliceParam(name, args[0])
		if err != nil {
			return nil, err
		}
		n, target := stdlib.SliceLen(s), args[1]
		cmpAt := func(i int) int64 {
			el := stdlib.SliceElemAt(s, i)
			if withFunc {
				return stdlib.CallInt(vc, args[2], el, target)
			}
			return stdlib.CmpScript(el, target)
		}
		i, j := 0, n
		for i < j {
			m := int(uint(i+j) >> 1)
			if cmpAt(m) < 0 {
				i = m + 1
			} else {
				j = m
			}
		}
		found := i < n && cmpAt(i) == 0
		return &runtime.Tuple{Elems: []runtime.Value{int64(i), found}}, nil
	}}
}

// slicesReverse is gslices.Reverse: the elements swap in place; a nil
// slice, or one of zero-size elements (all alike), has nothing to move.
func slicesReverse() *runtime.BuiltinFunc {
	const name = "slices.Reverse"
	return &runtime.BuiltinFunc{Name: name, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%s needs 1 arg, got %d", name, len(args))
		}
		s, err := stdlib.SliceParamAny(name, args[0])
		if err != nil {
			return nil, err
		}
		if s != nil && !s.Virtual() {
			if bs, ok := s.Bytes(); ok {
				gslices.Reverse(bs)
			} else {
				for i, j := int64(0), s.Len()-1; i < j; i, j = i+1, j-1 {
					a, b := s.Elem(i), s.Elem(j)
					s.SetElem(i, b)
					s.SetElem(j, a)
				}
			}
			s.CommitHost()
		}
		return runtime.NIL, nil
	}}
}

// slicesInsert is gslices.Insert(s, i, v...): Go's own algorithm runs
// over the script slice's backing array, so spare capacity is reused and
// a bad index panics with the boundsError the script recovers. Inserting
// into a nil slice builds a new one of the same type; inserting nothing
// returns s itself.
func slicesInsert() *runtime.BuiltinFunc {
	const name = "slices.Insert"
	return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 2 {
			return nil, fmt.Errorf("%s(slice, i, elems...) needs at least 2 args, got %d", name, len(args))
		}
		edit, err := sliceEditOperands(vc, name, args, 2)
		if err != nil {
			return nil, err
		}
		s, typ, vs := edit.s, edit.typ, edit.elems
		bs, vsb, compact := edit.base, edit.elemBytes, edit.compact
		if compact {
			out := gslices.Insert(bs, stdlib.IntOf(args[1]), vsb...)
			if len(vs) == 0 {
				return args[0], nil
			}
			return stdlib.RetagSlice(args[0], runtime.NewByteSlice(out, typ)), nil
		}
		base := stdlib.SliceElems(s)
		out := gslices.Insert(base, stdlib.IntOf(args[1]), vs...)
		if len(vs) == 0 {
			return args[0], nil // the index was checked; s is returned as is
		}
		if cap(out) > cap(base) {
			// the fresh backing copies every element, like gc's
			// growslice memcpy: a struct element must not alias the
			// old array's struct.
			for i, e := range out {
				out[i] = vc.Copy(e)
			}
		}
		// a grown array's spare capacity holds holes where Go has zeros.
		stdlib.FillHoles(vc, typ, out[len(out):cap(out)])
		return stdlib.RetagSlice(args[0], runtime.NewSlice(out, typ)), nil
	}}
}

// slicesDelete is gslices.Delete(s, i, j): the elements move down over
// [i, j) in the backing array and the vacated tail is zeroed, so slices
// re-sliced from the original observe the deletion. A nil slice stays
// nil; a bad range panics with the boundsError the script recovers.
func slicesDelete() *runtime.BuiltinFunc {
	const name = "slices.Delete"
	return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("%s(slice, i, j) needs 3 args, got %d", name, len(args))
		}
		s, err := stdlib.SliceParam(name, args[0])
		if err != nil {
			return nil, err
		}
		if bs, ok := sliceBytesOf(s); ok {
			out := gslices.Delete(bs, stdlib.IntOf(args[1]), stdlib.IntOf(args[2]))
			return stdlib.RetagSlice(args[0], runtime.NewByteSlice(out, stdlib.SliceParamTyp(s, args[0]))), nil
		}
		base := stdlib.SliceElems(s)
		out := gslices.Delete(base, stdlib.IntOf(args[1]), stdlib.IntOf(args[2]))
		if s == nil {
			return args[0], nil // only the empty range [0, 0) passed the bounds check
		}
		typ := stdlib.SliceParamTyp(s, args[0])
		if len(out) < len(base) {
			stdlib.FillHoles(vc, typ, base[len(out):])
		}
		return stdlib.RetagSlice(args[0], runtime.NewSlice(out, typ)), nil
	}}
}

// slicesRepeat is gslices.Repeat(s, n): a new slice (never nil, even for
// a nil s or n == 0) of n copies of s, sized exactly len(s)*n.
func slicesRepeat() *runtime.BuiltinFunc {
	const name = "slices.Repeat"
	return &runtime.BuiltinFunc{Name: name, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%s needs 2 args, got %d", name, len(args))
		}
		s, err := stdlib.SliceParam(name, args[0])
		if err != nil {
			return nil, err
		}
		n := stdlib.IntOf(args[1])
		if n < 0 {
			panic(&runtime.Panic{Value: "cannot be negative"})
		}
		el := stdlib.SliceElems(s)
		if len(el) > 0 && n > math.MaxInt/len(el) {
			panic(&runtime.Panic{Value: "the result of (len(x) * count) overflows"})
		}
		out := make([]runtime.Value, 0, len(el)*n)
		for range n {
			for _, v := range el {
				out = append(out, runtime.Copy(v))
			}
		}
		return stdlib.RetagSlice(args[0], runtime.PackElems(out, stdlib.SliceParamTyp(s, args[0]))), nil
	}}
}

// slicesConcat is gslices.Concat: the arguments' elements in one new
// slice, typed after the arguments. It is nil when there are no
// elements at all, like Go's (Grow(nil, 0) is nil), and any argument may
// be nil.
func slicesConcat() *runtime.BuiltinFunc {
	const name = "slices.Concat"
	return &runtime.BuiltinFunc{Name: name, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		var (
			typ   *runtime.TypeDef
			first runtime.Value
			size  int
			parts = make([][]runtime.Value, len(args))
		)
		for i, a := range args {
			s, err := stdlib.SliceParam(name, a)
			if err != nil {
				return nil, err
			}
			parts[i] = stdlib.SliceElems(s)
			size += len(parts[i])
			if t := stdlib.SliceParamTyp(s, a); typ == nil && t != nil {
				typ, first = t, a
			}
		}
		if size == 0 {
			if typ == nil {
				return runtime.NIL, nil
			}
			return stdlib.NilSliceLike(first, typ), nil
		}
		out := make([]runtime.Value, 0, size)
		for _, p := range parts {
			for _, v := range p {
				out = append(out, runtime.Copy(v))
			}
		}
		return stdlib.RetagSlice(first, runtime.PackElems(out, typ)), nil
	}}
}
