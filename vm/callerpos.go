package vm

import (
	"go/token"

	"github.com/podhmo/minigo/internal/runtime"
)

// CallerPosition implements [runtime.CallerPositioner]: the innermost
// position-bearing script frame's current instruction position, which is
// the host call's call site while a builtin runs.
func (v *VM) CallerPosition() (token.Position, bool) {
	for _, fr := range v.CallerFrames() {
		if fr.Position.Filename != "" && fr.Position.Line > 0 {
			return fr.Position, true
		}
	}
	return token.Position{}, false
}

// CallerFrames implements [runtime.CallerFramer]. The slice is newest-first
// and a snapshot: host code can scan it without borrowing the VM's frame
// slice.
func (v *VM) CallerFrames() []runtime.CallerFrame {
	if len(v.frames) == 0 {
		return nil
	}
	out := make([]runtime.CallerFrame, 0, len(v.frames))
	for i := len(v.frames) - 1; i >= 0; i-- {
		f := v.frames[i]
		if f.fn == nil {
			continue
		}
		fr := runtime.CallerFrame{Func: f.fn}
		if f.fn.Pkg != nil {
			if pos := f.pos(); pos.IsValid() && f.fn.Pkg.Fset != nil {
				fr.Position = f.fn.Pkg.Fset.Position(pos)
			}
		}
		out = append(out, fr)
	}
	return out
}
