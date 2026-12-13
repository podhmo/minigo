package minigo

import (
	stdlibcolor "github.com/podhmo/minigo/internal/stdlib/color"
	stdlibcrc32 "github.com/podhmo/minigo/internal/stdlib/crc32"
	stdlibmath "github.com/podhmo/minigo/internal/stdlib/math"
	stdlibmrand "github.com/podhmo/minigo/internal/stdlib/mrand"
	stdlibpng "github.com/podhmo/minigo/internal/stdlib/png"
)

// registerStdlibMedia registers numeric, hash and image packages whose
// source implementations bottom out in architecture-specific or compression
// internals unsuitable for interpretation.
func (e *Engine) registerStdlibMedia(h *hostHelpers) {
	e.pending.Register("math", func() { stdlibmath.Install(e.bindBound, h) })
	e.pending.Register("math/rand", func() { stdlibmrand.Install(e.bindBound) })
	e.pending.Register("hash/crc32", func() { stdlibcrc32.Install(e.bindBound) })
	e.pending.Register("image/color", func() { stdlibcolor.Install(e.bindBound) })
	e.pending.Register("image/png", func() { stdlibpng.Install(e.bindBound) })
}
