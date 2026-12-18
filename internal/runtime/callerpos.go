package runtime

import "go/token"

// CallerFrame is one live script frame as host diagnostics see it: the
// function running there and its current script position. Position is
// zero when the frame carries no valid source position.
type CallerFrame struct {
	Func     *Function
	Position token.Position
}

// CallerPositioner reports the script position of the host call now
// executing — the innermost position-bearing frame's current call site.
// Host facades use it for diagnostics; ok=false means the caller has no
// live script frame or the frame carries no position.
type CallerPositioner interface {
	CallerPosition() (token.Position, bool)
}

// CallerFramer lists live script frames newest-first. Host facades that
// implement helper-frame elision use it to choose the outer non-helper
// call site instead of the innermost position.
type CallerFramer interface {
	CallerFrames() []CallerFrame
}
