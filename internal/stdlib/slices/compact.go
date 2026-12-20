package slices

import (
	"fmt"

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
