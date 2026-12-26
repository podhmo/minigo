package minigo

import (
	"fmt"

	"github.com/podhmo/minigo/internal/replhooks"
	"github.com/podhmo/minigo/internal/runtime"
	stdfmt "github.com/podhmo/minigo/internal/stdlib/fmt"
	stdinspect "github.com/podhmo/minigo/internal/stdlib/inspect"
)

// InternalReplHooks returns the session's internals in the shape the REPL
// front-end (github.com/podhmo/minigo/repl) drives. It is not part of the
// public embedding contract: the returned type is internal and unstable.
// Embedders use repl.New; call [Engine.NewSession] first when the hooks
// must not share this engine's package state.
func (e *Engine) InternalReplHooks() *replhooks.Hooks {
	return &replhooks.Hooks{
		Fset:     e.fset,
		Builtins: e.builtins,
		Specials: e.specials,
		Types:    sourceTypeResolver{e.td},
		Binds:    e.names.Pkgs(),
		Cfg:      e.cfg,
		Resolver: e.resolver,
		Cwd:      e.cwd,

		Fresh: func() *replhooks.Hooks { return e.NewSession().InternalReplHooks() },

		NewVM:     e.newVM,
		Call:      e.Call,
		EvalExpr:  e.EvalExpr,
		Bootstrap: e.bootstrap,

		LoadPath:        e.loadPath,
		LoadPathFrom:    e.loadPathFrom,
		LoadDir:         e.loadDir,
		PackageNameFrom: e.packageNameFrom,
		BoundPackages:   e.BoundPackages,
		LookupDeclIn:    stdinspect.LookupDeclIn,
		Materialize:     e.materialize,

		MethodFunc:     e.methodFunc,
		MethodFuncs:    e.td.MethodFuncs,
		FieldTypes:     e.td.FieldTypes,
		ElemOf:         e.td.ElemOf,
		PeelAliasTd:    e.td.PeelAliasTd,
		ResolveTypeRef: e.td.ResolveTypeRef,

		BindCompiles: e.bindCompiles,
		FormatValue: func(c runtime.VMCaller, x runtime.Value) fmt.Formatter {
			return stdfmt.NewFmtValue(c, x)
		},
	}
}
