package mtesting

import (
	"fmt"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// LogLine appends one decorated log line ("pos: msg"); in -v mode it
// also streams eagerly through the suite's sink — always a single
// indent: only the buffered --- lines nest per level in go test.
func (t *T) LogLine(msg string) { t.logLineAt(t.pos, msg) }

func (t *T) logLineAt(pos, msg string) {
	line := pos + ": " + msg
	t.appendEvent(Event{Log: line})
	if t.suite.Verbose && t.suite.Emit != nil {
		t.suite.Emit("    " + line)
	}
}

// markHelper records the script function now invoking t.Helper. Like
// testing.T, the mark belongs to the function rather than one activation.
func (t *T) markHelper(vc runtime.VMCaller) {
	cf, ok := vc.(runtime.CallerFramer)
	if !ok {
		return
	}
	frames := cf.CallerFrames()
	if len(frames) == 0 || frames[0].Func == nil {
		return
	}
	t.mu.Lock()
	if t.helpers == nil {
		t.helpers = map[*runtime.Function]bool{}
	}
	t.helpers[frames[0].Func] = true
	t.mu.Unlock()
}

func (t *T) isHelper(fn *runtime.Function) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.helpers[fn]
}

// callPosition resolves the script call site of the facade method through
// the caller's optional frame capability, eliding functions marked by
// t.Helper. It falls back to the innermost position capability and then to
// the test declaration position for thin callers and host-only uses.
func (t *T) callPosition(vc runtime.VMCaller) string {
	if cf, ok := vc.(runtime.CallerFramer); ok {
		for _, fr := range cf.CallerFrames() {
			if fr.Func != nil && t.isHelper(fr.Func) {
				continue
			}
			dir := ""
			if fr.Func != nil && fr.Func.Pkg != nil {
				dir = fr.Func.Pkg.Dir
			}
			if pos := formatPosition(fr.Position, dir); pos != "" {
				return pos
			}
		}
	}
	if cp, ok := vc.(runtime.CallerPositioner); ok {
		if pos, ok := cp.CallerPosition(); ok {
			if spelled := formatPosition(pos, ""); spelled != "" {
				return spelled
			}
		}
	}
	return t.pos
}

func formatPosition(pos token.Position, dir string) string {
	if pos.Filename == "" || pos.Line <= 0 {
		return ""
	}
	file := pos.Filename
	if dir != "" {
		if rel, err := filepath.Rel(dir, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			file = filepath.ToSlash(rel)
		}
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(file), pos.Line)
}

// logMsg appends one log entry at the test declaration position; script
// method calls use logMsgAt so their own call site decorates the line.
func (t *T) logMsg(msg string) { t.logMsgAt(nil, msg) }

// logMsgAt appends one log entry; logging after Finish is the go test
// "Log in goroutine after test has completed" error.
func (t *T) logMsgAt(vc runtime.VMCaller, msg string) {
	pos := t.callPosition(vc)
	if t.isFinished() {
		// post-finish logs have nowhere to go: record under the test
		// anyway so the suite keeps them visible rather than dropping.
		t.appendEvent(Event{Log: pos + ": " + msg})
		return
	}
	t.logLineAt(pos, msg)
}
