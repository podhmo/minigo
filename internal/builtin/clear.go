package builtin

import "github.com/podhmo/minigo/internal/runtime"

func clearSlice(v runtime.VMCaller, m *runtime.Slice) {
	if bs, ok := m.Bytes(); ok {
		clear(bs)
		if m.Host.IsValid() {
			m.CommitHost()
		}
		return
	}
	if m.Virtual() {
		return
	}
	zero := v.ElemZero(m.Typ)
	for i := int64(0); i < m.Len(); i++ {
		m.SetElem(i, zero)
	}
}
