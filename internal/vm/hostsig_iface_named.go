package vm

import (
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostNamedIfaceExact decides whether td is exactly the named host
// interface rt: a named interface is identical only to itself, so a
// method-set cover would conflate two distinct interfaces that happen
// to declare the same methods. decided is false when no identity
// channel exists — rt's twin does not resolve (builtins like error, or
// interfaces of packages the engine never loaded) — and the caller
// falls back to the method-set cover as the approximation.

func (v *VM) hostNamedIfaceExact(td *runtime.TypeDef, rt hostbridge.Type) (exact, decided bool) {
	if rt.Kind() != hostbridge.KindInterface || td == nil {
		return false, false
	}
	if hostbridge.HostTwinOf(rt, td) {
		return true, true
	}
	// Bound, proxied and aliased typedefs can carry the same type under
	// another spelling — their identity flows through the twin channel.
	bound := td.HostNew != nil || td.HostIdent != nil || td.HostScalar != nil
	if !bound {
		rtNamed := rt.Name() != ""
		switch {
		case len(td.TParams) > 0 && len(td.Binds) > 0:
			// An instantiated generic interface is identical only to
			// the same origin instantiated at the same arguments: the
			// method set cannot tell G[int] from G[string] when the
			// methods never mention T.
			if !hostGenericOriginMatch(rt, td) {
				return false, true
			}
			if instName, ok := v.hostGenericInstName(rt, td); ok {
				return rt.Name() == instName, true
			}
		case td.Pkg == nil && td.Name == "any":
			// any is an alias of the empty interface literal: identical
			// to the unnamed empty interface only.
			return rt.Name() == "" && rt.NumMethod() == 0, true
		case td.Name == "":
			// An anonymous interface literal is a structural type: never
			// identical to a named type, no matter how the method sets
			// overlap. Only another anonymous interface compares by
			// method set — decided nowhere here.
			if rtNamed {
				return false, true
			}
			return false, false
		default:
			// A named source type identifies with a host type only when
			// the declaring package path and the type name agree, so a
			// mismatch decides here: resolving rt's twin would install
			// the host package even when the script never imports it.
			// A named type is never identical to an anonymous interface
			// or an instantiation either.
			if !rtNamed || strings.Contains(rt.Name(), "[") {
				return false, true
			}
			var path string
			if td.Pkg != nil {
				path = td.Pkg.Path
			}
			// A typedef name can carry its declaring package in qualified
			// form (`image/color.Color`); the host name is always bare.
			local := td.Name
			if strings.HasPrefix(local, path+".") {
				local = local[len(path)+1:]
			} else if i := strings.LastIndexByte(local, '.'); i >= 0 {
				local = local[i+1:]
			}
			return path == rt.PkgPath() && local == rt.Name(), true
		}
	}
	if rt.Name() == "" {
		return false, false
	}
	if v.H.HostTwin != nil {
		if twin := v.H.HostTwin(rt); twin != nil {
			return v.sameTypedef(twin, td), true
		}
	}
	return false, false
}
