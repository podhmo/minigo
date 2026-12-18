package hostbridge

import (
	"image"
	"image/color"

	"github.com/podhmo/minigo/internal/runtime"
)

// The methods below widen scriptIface's static surface to the small
// image/color interface family. adaptIface still probes the script value
// for every method the target interface requires, so declaring these here
// does not make an unrelated script value satisfy image.Image or
// color.Color; it only gives reflect a concrete proxy shape those
// interfaces can be assigned to.

func (s *scriptIface) ColorModel() color.Model {
	rs := s.mustCall("ColorModel")
	return s.m.colorModelOut(s.vc, rs, 0)
}

func (s *scriptIface) Bounds() image.Rectangle {
	rs := s.mustCall("Bounds")
	return rectangleOut(s.vc, rs, 0)
}

func (s *scriptIface) At(x, y int) color.Color {
	rs := s.mustCall("At", int64(x), int64(y))
	return s.m.colorOut(s.vc, rs, 0)
}

func (s *scriptIface) RGBA() (r, g, b, a uint32) {
	rs := s.mustCall("RGBA")
	return uint32Out(rs, 0), uint32Out(rs, 1), uint32Out(rs, 2), uint32Out(rs, 3)
}

func (s *scriptIface) Convert(c color.Color) color.Color {
	rs := s.mustCall("Convert", &runtime.GoValue{V: c})
	return s.m.colorOut(s.vc, rs, 0)
}

func uint32Out(rs []runtime.Value, i int) uint32 {
	return uint32(uintScalar(rs, i))
}

func uintScalar(rs []runtime.Value, i int) uint64 {
	if i >= len(rs) {
		return 0
	}
	switch n := runtime.Unwrap(rs[i]).(type) {
	case int64:
		return uint64(n)
	case uint64:
		return n
	case uint32:
		return uint64(n)
	case int:
		return uint64(n)
	case float64:
		return uint64(n)
	case *runtime.GoValue:
		if u, ok := n.V.(uint64); ok {
			return u
		}
		if u, ok := n.V.(uint32); ok {
			return uint64(u)
		}
	}
	return 0
}

func (m *Marshal) colorOut(vc runtime.MemberCaller, rs []runtime.Value, i int) color.Color {
	if i >= len(rs) {
		return color.RGBA{}
	}
	if gv, ok := runtime.Unwrap(rs[i]).(*runtime.GoValue); ok {
		if c, ok := gv.V.(color.Color); ok {
			return c
		}
	}
	if runtime.HasIfaceMethod(vc, rs[i], "RGBA") {
		return &scriptIface{vc: vc, recv: rs[i], m: m}
	}
	return color.RGBA{}
}

func (m *Marshal) colorModelOut(vc runtime.MemberCaller, rs []runtime.Value, i int) color.Model {
	if i >= len(rs) {
		return color.RGBAModel
	}
	if gv, ok := runtime.Unwrap(rs[i]).(*runtime.GoValue); ok {
		if cm, ok := gv.V.(color.Model); ok {
			return cm
		}
	}
	if runtime.HasIfaceMethod(vc, rs[i], "Convert") {
		return &scriptIface{vc: vc, recv: rs[i], m: m}
	}
	return color.RGBAModel
}

func rectangleOut(vc runtime.MemberCaller, rs []runtime.Value, i int) image.Rectangle {
	if i >= len(rs) {
		return image.Rectangle{}
	}
	v := rs[i]
	if gv, ok := runtime.Unwrap(v).(*runtime.GoValue); ok {
		switch r := gv.V.(type) {
		case image.Rectangle:
			return r
		case *image.Rectangle:
			return *r
		}
	}
	minv, ok := vc.Member(v, "Min")
	if !ok {
		return image.Rectangle{}
	}
	maxv, ok := vc.Member(v, "Max")
	if !ok {
		return image.Rectangle{}
	}
	return image.Rectangle{Min: pointOut(vc, minv), Max: pointOut(vc, maxv)}
}

func pointOut(vc runtime.MemberCaller, v runtime.Value) image.Point {
	if gv, ok := runtime.Unwrap(v).(*runtime.GoValue); ok {
		switch p := gv.V.(type) {
		case image.Point:
			return p
		case *image.Point:
			return *p
		}
	}
	xv, _ := vc.Member(v, "X")
	yv, _ := vc.Member(v, "Y")
	return image.Point{X: intScalar(xv), Y: intScalar(yv)}
}

func intScalar(v runtime.Value) int {
	switch n := runtime.Unwrap(v).(type) {
	case int64:
		return int(n)
	case int:
		return n
	case float64:
		return int(n)
	case *runtime.GoValue:
		if i, ok := n.V.(int); ok {
			return i
		}
	}
	return 0
}

func (s *scriptIface) mustCall(name string, args ...runtime.Value) []runtime.Value {
	rs, err := s.call(name, args...)
	if err != nil {
		panic(err)
	}
	return rs
}
