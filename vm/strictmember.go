package vm

import "github.com/podhmo/minigo/internal/runtime"

func (v *VM) strictMember(base runtime.Value, name string) (runtime.Value, bool) {
	fr := &frame{fn: &runtime.Function{Name: "<member>"}, v: v, base: len(v.vals)}
	return v.selectMember(fr, base, name), true
}

// StrictMember implements [runtime.StrictMemberLookup].
func (v *VM) StrictMember(base runtime.Value, name string) (runtime.Value, bool) {
	return v.strictMember(base, name)
}

// Host interface/error proxies probe methods before invoking them. These two
// metadata operations may therefore happen on a retained caller off-owner.
func (c processCaller) strictMember(value runtime.Value, name string) (runtime.Value, bool) {
	return c.callbackVM().strictMember(value, name)
}

// StrictMember keeps strict selection on the callback's private metadata
// when a retained proxy invokes a method off the owner goroutine.
func (c processCaller) StrictMember(value runtime.Value, name string) (runtime.Value, bool) {
	return c.callbackVM().strictMember(value, name)
}
