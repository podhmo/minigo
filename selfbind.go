package minigo

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdlibhost "github.com/podhmo/minigo/internal/stdlib/host"
	stdlibimportmanager "github.com/podhmo/minigo/internal/stdlib/importmanager"
	stdinspect "github.com/podhmo/minigo/internal/stdlib/inspect"
	"github.com/podhmo/minigo/resolve"
)

// registerMinigoBindings registers the embedding-facing packages whose
// implementation lives in this repository. They are host-bound for the
// same reason as the stdlib intrinsics, but unlike stdlib packages they
// are part of minigo's own programmable API.
func (e *Engine) registerMinigoBindings(h *hostHelpers) {
	e.pending.Register("github.com/podhmo/minigo/host", func() { stdlibhost.Install(e.bindBound, h, h.env) })
	e.pending.Register("github.com/podhmo/minigo/pkg/importmanager", func() { stdlibimportmanager.Install(e.bindBound, h) })
	// A nested engine can replace its resolver, so exposing the constructor
	// under AllowedRoots would escape the outer confinement. As with
	// os/exec, restricted engines see a bound but empty package.
	e.pending.Register("github.com/podhmo/minigo", func() {
		symbols := map[string]runtime.Value{}
		if len(e.cfg.AllowedRoots) == 0 {
			symbols = minigoSelfSymbols(e)
		}
		e.bindBound("github.com/podhmo/minigo", symbols)
	})
	e.pending.Register("github.com/podhmo/minigo/resolve", func() {
		symbols := map[string]runtime.Value{}
		if len(e.cfg.AllowedRoots) == 0 {
			symbols = resolveSelfSymbols()
		}
		e.bindBound("github.com/podhmo/minigo/resolve", symbols)
	})
	stdinspectHooks := stdinspect.Hooks{
		LoadPath:        e.loadPath,
		LoadPathLenient: e.loadPathLenient,
		LoadDirLenient:  e.loadDirLenient,
		LoadFileLenient: e.loadFileLenient,
		FSPath:          e.fsPath,
		BuildConfig:     func() resolve.BuildConfig { return e.cfg },
		Materialize:     e.materialize,
		BoundOf:         e.BoundOf,
		SourceOf:        e.SourceOf,
	}
	e.pending.Register("github.com/podhmo/minigo/inspect", func() { stdinspect.Install(e.bindBound, stdinspectHooks) })
}

// minigoSelfSymbols is the host table scripts receive when they import
// github.com/podhmo/minigo itself. Interpreting the engine's own source
// inside the engine cannot produce a working engine: the host-side
// construction invariants behind NewEngine are part of the embedding API.
// Methods are not listed here; host reflection dispatches them on the
// *Engine values NewEngine returns.
func minigoSelfSymbols(e *Engine) map[string]runtime.Value {
	namedBasic := func(name, underlying string, zero any) *runtime.TypeDef {
		td := &runtime.TypeDef{Name: "minigo." + name, Kind: runtime.KindNamedBasic, HostScalar: zero}
		if underlying != "" {
			td.Anon = ast.NewIdent(underlying)
		}
		return td
	}
	hostTypeAs := func(name string, x any) *runtime.TypeDef {
		td := HostTypeOf(x)
		td.Name = name
		return td
	}
	return map[string]runtime.Value{
		"Engine":         HostTypeOf(Engine{}),
		"Result":         HostTypeOf(Result{}),
		"ScriptProfiler": hostTypeAs("minigo.ScriptProfiler", ScriptProfiler{}),
		"VetResult":      hostTypeAs("minigo.VetResult", VetResult{}),
		"Option":         namedBasic("Option", "", Option(nil)),
		"BindOption":     namedBasic("BindOption", "", BindOption(nil)),
		"InitMode":       namedBasic("InitMode", "int", InitMode(0)),
		"PackageMode":    namedBasic("PackageMode", "int", PackageMode(0)),

		"GoCompatibleInit": GoCompatibleInit,
		"LazyInit":         LazyInit,
		"ModeAuto":         ModeAuto,
		"ModeSource":       ModeSource,
		"ModeDeny":         ModeDeny,

		"NewEngine":             stdlib.WrapBind("minigo.NewEngine", e.nestedNewEngine),
		"NewScriptProfiler":     stdlib.WrapBind("minigo.NewScriptProfiler", NewScriptProfiler),
		"WithBuildConfig":       stdlib.WrapBind("minigo.WithBuildConfig", WithBuildConfig),
		"WithInitMode":          stdlib.WrapBind("minigo.WithInitMode", WithInitMode),
		"WithPackageModes":      stdlib.WrapBind("minigo.WithPackageModes", e.nestedWithPackageModes),
		"WithAllowedRoots":      stdlib.WrapBind("minigo.WithAllowedRoots", WithAllowedRoots),
		"WithHostPolicy":        stdlib.WrapBind("minigo.WithHostPolicy", e.nestedWithHostPolicy),
		"WithOutput":            stdlib.WrapBind("minigo.WithOutput", WithOutput),
		"WithArgs":              stdlib.WrapBind("minigo.WithArgs", WithArgs),
		"WithStrictLazyCompile": stdlib.WrapBind("minigo.WithStrictLazyCompile", WithStrictLazyCompile),
		"WithScriptProfiler":    stdlib.WrapBind("minigo.WithScriptProfiler", WithScriptProfiler),
		"WithBytecodeVerify":    stdlib.WrapBind("minigo.WithBytecodeVerify", WithBytecodeVerify),
		"WithAssetAudit":        stdlib.WrapBind("minigo.WithAssetAudit", WithAssetAudit),
		"WithWorkingDir":        stdlib.WrapBind("minigo.WithWorkingDir", WithWorkingDir),
		"BindAs":                stdlib.WrapBind("minigo.BindAs", BindAs),
		"Format":                stdlib.WrapBind("minigo.Format", Format),
		"WrapFunc":              stdlib.WrapBind("minigo.WrapFunc", WrapFunc),
		"WrapFuncResults":       stdlib.WrapBind("minigo.WrapFuncResults", WrapFuncResults),
		"HostTypeOf":            stdlib.WrapBind("minigo.HostTypeOf", HostTypeOf),
		"ValueOf":               stdlib.WrapBind("minigo.ValueOf", ValueOf),
	}
}

// resolveSelfSymbols host-binds the public resolver API root-package
// options expose. BuildConfig especially must be a real host struct:
// minigo.WithBuildConfig consumes it by value across the host boundary.
func resolveSelfSymbols() map[string]runtime.Value {
	return map[string]runtime.Value{
		"BuildConfig":    HostTypeOf(resolve.BuildConfig{}),
		"PackageMeta":    HostTypeOf(resolve.PackageMeta{}),
		"RepoPackage":    HostTypeOf(resolve.RepoPackage{}),
		"GoScanResolver": HostTypeOf(resolve.GoScanResolver{}),
		"GoScanOption": &runtime.TypeDef{
			Name: "resolve.GoScanOption", Kind: runtime.KindNamedBasic,
			HostScalar: resolve.GoScanOption(nil),
		},
		"Resolver":         stdlib.InterfaceType[resolve.Resolver]("resolve.Resolver"),
		"FileListResolver": stdlib.InterfaceType[resolve.FileListResolver]("resolve.FileListResolver"),

		"FileImportPrefix":      resolve.FileImportPrefix,
		"ErrNoBuildableGoFiles": resolve.ErrNoBuildableGoFiles,
		"ErrUnresolved":         resolve.ErrUnresolved,
		"FileScopeFiles":        stdlib.WrapBind("resolve.FileScopeFiles", resolve.FileScopeFiles),
		"ReadPackageFiles":      stdlib.WrapBind("resolve.ReadPackageFiles", resolve.ReadPackageFiles),
		"ImportsC":              stdlib.WrapBind("resolve.ImportsC", resolve.ImportsC),
		"LooksLikeDir":          stdlib.WrapBind("resolve.LooksLikeDir", resolve.LooksLikeDir),
		"ModuleLang":            stdlib.WrapBind("resolve.ModuleLang", resolve.ModuleLang),
		"ModulePath":            stdlib.WrapBind("resolve.ModulePath", resolve.ModulePath),
		"RequiredVersion":       stdlib.WrapBind("resolve.RequiredVersion", resolve.RequiredVersion),
		"WithGOROOT":            stdlib.WrapBind("resolve.WithGOROOT", resolve.WithGOROOT),
		"NewGoScanResolver":     stdlib.WrapBind("resolve.NewGoScanResolver", resolve.NewGoScanResolver),
		"ScanRepo":              stdlib.WrapBind("resolve.ScanRepo", resolve.ScanRepo),
	}
}

// nestedNewEngine resolves only startDir in the parent's virtual cwd; later
// Run/Package dir refs keep host-resolver semantics. It inherits the parent's
// security posture even when script options try to replace it. AllowedRoots
// are handled at registration: Engine.WithResolver would otherwise replace the confined resolver.
func (e *Engine) nestedNewEngine(startDir string, opts ...Option) *Engine {
	if p, err := e.fsPath(startDir); err == nil {
		startDir = p
	}
	opts = append([]Option(nil), opts...)
	if e.hostPolicy != nil {
		parent := e.hostPolicy
		opts = append(opts, Option(func(ne *Engine) {
			child := ne.hostPolicy
			if child == nil {
				ne.hostPolicy = parent
			} else {
				ne.hostPolicy = func(path, symbol string) bool { return parent(path, symbol) && child(path, symbol) }
			}
		}))
	}
	denied := deniedPackageModes(e.pkgModes)
	if len(denied) > 0 {
		opts = append(opts, Option(func(ne *Engine) {
			if ne.pkgModes == nil {
				ne.pkgModes = map[string]PackageMode{}
			}
			for path, mode := range denied {
				ne.pkgModes[path] = mode
			}
		}))
	}
	return NewEngine(startDir, opts...)
}

func deniedPackageModes(modes map[string]PackageMode) map[string]PackageMode {
	denied := map[string]PackageMode{}
	for path, mode := range modes {
		if mode == ModeDeny {
			denied[path] = mode
		}
	}
	return denied
}

// nestedWithPackageModes composes a script-visible package-mode option
// with the outer engine's denials. Applying it after construction can
// change or narrow other modes, but never re-enables a parent-denied path.
func (e *Engine) nestedWithPackageModes(modes map[string]PackageMode) Option {
	base := WithPackageModes(modes)
	denied := deniedPackageModes(e.pkgModes)
	if len(denied) == 0 {
		return base
	}
	return func(ne *Engine) {
		base(ne)
		if ne.pkgModes == nil {
			ne.pkgModes = map[string]PackageMode{}
		}
		for path, mode := range denied {
			ne.pkgModes[path] = mode
		}
	}
}

// nestedWithHostPolicy composes a script-visible policy option with the
// outer engine's policy. Applying the option after construction can narrow
// the child further, but never re-enable a symbol the parent denied.
func (e *Engine) nestedWithHostPolicy(allow func(importPath, symbol string) bool) Option {
	if e.hostPolicy == nil {
		return WithHostPolicy(allow)
	}
	parent := e.hostPolicy
	return func(ne *Engine) {
		if allow == nil {
			ne.hostPolicy = parent
			return
		}
		ne.hostPolicy = func(path, symbol string) bool { return parent(path, symbol) && allow(path, symbol) }
	}
}
