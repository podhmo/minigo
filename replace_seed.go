package minigo

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
)

func (e *Engine) seedSourceReplacement(p *runtime.Package, name string, value runtime.Value) error {
	if _, err := e.sourceReplacementValue(p, name, value); err != nil {
		return err
	}
	p.Globals.Set(name, sourceReplacementInitWrapper(p, name, value))
	return nil
}

func seedInvalidSourceReplacement(p *runtime.Package, name string, cause error) {
	invalid := &runtime.BuiltinFunc{
		Name: p.Path + "." + name,
		Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return nil, fmt.Errorf("stale source replacement %s.%s: %w", p.Path, name, cause)
		},
	}
	p.Globals.Set(name, sourceReplacementInitWrapper(p, name, invalid))
}
