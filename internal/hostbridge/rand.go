package hostbridge

import "github.com/podhmo/minigo/runtime"

// scriptSource is the narrow host proxy for math/rand's Source family.
// Unlike scriptIface it exposes only the methods being adapted, so host
// code cannot discover a Seed or Uint64 method the script never declared
// through an opportunistic type assertion.
type scriptSource struct {
	core *scriptIface
}

type scriptSource64 struct {
	*scriptSource
}

func scriptSourceProxy(vc runtime.MemberCaller, recv runtime.Value, m *Marshal) any {
	base := &scriptSource{core: &scriptIface{vc: vc, recv: recv, m: m}}
	if runtime.HasIfaceMethod(vc, recv, "Uint64") {
		return &scriptSource64{scriptSource: base}
	}
	return base
}

func (s *scriptSource) ScriptValue() runtime.Value { return s.core.recv }

func (s *scriptSource) Int63() int64 {
	rs := s.core.mustCall("Int63")
	return intOut(rs, 0)
}

func (s *scriptSource) Seed(seed int64) {
	s.core.mustCall("Seed", seed)
}

func (s *scriptSource64) Uint64() uint64 {
	rs := s.core.mustCall("Uint64")
	return uint64Out(rs, 0)
}

func uint64Out(rs []runtime.Value, i int) uint64 {
	if i >= len(rs) {
		return 0
	}
	switch n := runtime.Unwrap(rs[i]).(type) {
	case int64:
		return uint64(n)
	case uint64:
		return n
	case int:
		return uint64(n)
	case float64:
		return uint64(n)
	case *runtime.GoValue:
		if u, ok := n.V.(uint64); ok {
			return u
		}
	}
	return 0
}
