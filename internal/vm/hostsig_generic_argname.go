package vm

import (
	"go/ast"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

func (v *VM) hostSimpleTypeArgName(x runtime.Value) (string, bool) {
	td, ok := x.(*runtime.TypeDef)
	if !ok || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	if td.Name == "" {
		// A composite type argument carries its shape as syntax:
		// reflect encodes composite arguments inside an instantiation
		// name, so spell it the same way. Type-parameter references
		// spell placeholders that never match, keeping the comparison
		// conservative.
		if td.Anon == nil {
			return "", false
		}
		if _, ok := td.Anon.(*ast.InterfaceType); ok {
			// reflect expands embedded interfaces into the flattened
			// method set — spell the flattening rather than the syntax.
			return v.hostReflectIfaceSpelling(td)
		}
		// A placeholder marks a shape source syntax cannot encode the
		// way reflect does — an embedded interface expands to the
		// flattened method set there. Treating it as a name would
		// reject even identical types, so report the argument as
		// unspellable and let the caller fall back to the structural
		// or twin channel.
		if s := runtime.TypReflectSpelling(td.Anon, td); s != "" && !strings.Contains(s, "\x00") {
			return s, true
		}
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
		} else {
			// rt.String() spells pkgname.Type[args]: the package split is
			// the head's last dot — a dot inside the instantiation
			// arguments (atomic.Pointer[time.Time]) is not a qualifier.
			head, suffix := local, ""
			if i := strings.IndexByte(head, '['); i >= 0 {
				head, suffix = head[:i], head[i:]
			}
			if i := strings.LastIndexByte(head, '.'); i >= 0 {
				head = head[i+1:]
			}
			local = head + suffix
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
