package minigo

import (
	"io"
	"time"

	"github.com/podhmo/minigo/internal/vm"
)

// ScriptProfiler samples script call stacks into a pprof profile of
// script functions and lines (read it with go tool pprof). Time parked on
// channel, select and host-join waits is excluded.
type ScriptProfiler struct {
	impl *vm.Profiler
}

// NewScriptProfiler starts a profiler sampling every period (10ms if
// <= 0). Pass it to [WithScriptProfiler]; Stop it when the run ends, then
// WriteTo the profile.
func NewScriptProfiler(period time.Duration) *ScriptProfiler {
	return &ScriptProfiler{impl: vm.NewProfiler(period)}
}

// Stop ends sampling; it is idempotent.
func (p *ScriptProfiler) Stop() {
	p.impl.Stop()
}

// WriteTo writes the samples as a gzipped pprof profile. Call it after
// [ScriptProfiler.Stop].
func (p *ScriptProfiler) WriteTo(w io.Writer) (int64, error) {
	return p.impl.WriteTo(w)
}

// WithScriptProfiler samples every script goroutine the engine runs into p.
func WithScriptProfiler(p *ScriptProfiler) Option {
	return func(e *Engine) { e.prof = p }
}

func (p *ScriptProfiler) vmProfiler() *vm.Profiler {
	if p == nil {
		return nil
	}
	return p.impl
}
