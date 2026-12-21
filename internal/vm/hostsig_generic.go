package vm

import (
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

type hostSigPair struct {
	source string
	host   hostbridge.Type
}

type hostSigSeen map[hostSigPair]bool

// hostGenericInstName spells the instantiated reflect Name implied by the
// source instantiation's binds. Only package-free scalars and package-level
// named type arguments are spellable here; anything else reports ok=false
// so the structural compare can decide whether it has enough information.
func (v *VM) hostGenericInstName(rt hostbridge.Type, td *runtime.TypeDef) (string, bool) {
	if rt == nil || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	args, ok := v.hostSimpleTypeArgNames(td)
	if !ok {
		return "", false
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	if i <= 0 {
		return "", false
	}
	return name[:i] + "[" + strings.Join(args, ",") + "]", true
}

func (v *VM) hostSimpleTypeArgName(x runtime.Value) (string, bool) {
	td, ok := x.(*runtime.TypeDef)
	if !ok || td == nil || td.Name == "" || len(td.OuterArgs) > 0 {
		return "", false
	}
	td = v.peelAlias(td)
	var base string
	if td.Pkg == nil {
		base = td.Name
		switch td.Name {
		case "byte":
			base = "uint8"
		case "rune":
			base = "int32"
		case "any":
			base = "interface {}"
		}
	} else {
		path := td.Pkg.Path
		local := td.Name
		if strings.HasPrefix(local, path+".") {
			local = local[len(path)+1:]
		} else if i := strings.LastIndexByte(local, '.'); i >= 0 {
			local = local[i+1:]
		}
		// A bound typedef may be published under another import path or
		// name. reflect's instantiation encoding always uses the host
		// type's original package path — so rewrite through the host
		// identity when it names the same type the typedef spells. A
		// disagreeing head means the typedef is a deliberate proxy (the
		// stdlib boxes atomic.Value in an AtomicBox), whose own spelling
		// is the canonical one; rewriting through the box would lose it.
		if ht := hostTypedefIdentity(td); ht != nil && ht.Name() != "" {
			htLocal := ht.Name()
			head := htLocal
			if i := strings.IndexByte(head, '['); i >= 0 {
				head = head[:i]
			}
			localHead := local
			if i := strings.IndexByte(localHead, '['); i >= 0 {
				localHead = localHead[:i]
			}
			if td.HostIdent != nil || head == localHead {
				path = ht.PkgPath()
				local = htLocal
				// A typedef with its own type parameters spells the
				// origin: the instantiation arguments come from its
				// binds. Without type parameters the typedef IS the
				// instantiation, and the reflect-encoded arguments are
				// part of its identity.
				if len(td.TParams) > 0 {
					if i := strings.IndexByte(local, '['); i >= 0 {
						local = local[:i]
					}
				}
			}
		}
		if path == "" || local == "" {
			return "", false
		}
		base = path + "." + local
	}
	if len(td.TParams) == 0 {
		return base, len(td.Binds) == 0
	}
	args, ok := v.hostSimpleTypeArgNames(td)
	if !ok {
		return "", false
	}
	return base + "[" + strings.Join(args, ",") + "]", true
}

func hostTypedefIdentity(td *runtime.TypeDef) hostbridge.Type {
	if td.HostIdent != nil {
		return td.HostIdent
	}
	if td.HostScalar != nil {
		return hostbridge.TypeOf(td.HostScalar)
	}
	if td.HostNew == nil {
		return nil
	}
	ht := runtime.HostType(td)
	if ht.Kind() == hostbridge.KindPointer && ht.Name() == "" && ht.Elem().Name() != "" {
		return ht.Elem()
	}
	return ht
}

func (v *VM) hostSimpleTypeArgNames(td *runtime.TypeDef) ([]string, bool) {
	_, own := runtime.InstArgs(td)
	if len(own) == 0 {
		return nil, false
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		if !a.Bound {
			return nil, false
		}
		s, ok := v.hostSimpleTypeArgName(a.Value)
		if !ok {
			return nil, false
		}
		args = append(args, s)
	}
	return args, true
}
