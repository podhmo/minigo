package vm

import (
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// keepTyp answers OpKeepTyp: the named type x's variable is declared with,
// or nil when x carries no named container type or the bind may be
// interface-typed (such a variable holds any type later).
func (v *VM) keepTyp(f *frame, x runtime.Value, ins bytecode.Instruction) *runtime.TypeDef {
	if ins.B < 0 {
		base := f.keptOperand(f.ch.Sites[ins.C])
		return v.fieldContainerTyp(base.x, base.field)
	}
	td := v.namedContainerTyp(x)
	if td == nil {
		return nil
	}
	if ins.B > 0 {
		if fn := f.keptOperand(f.ch.CallSites[ins.C]); !v.concreteResult(fn.x, int(ins.B)-1) {
			return nil
		}
		return td
	}
	if ins.C > 0 {
		name := f.ch.Consts[ins.C-1].(string)
		if td.Name[strings.LastIndexByte(td.Name, '.')+1:] != name {
			return nil
		}
	}
	return td
}

// keptOperand is what one site read its value from: the function a KeepFn
// call site called, or the base and name of a member OpSelect read.
type keptOperand struct {
	site  any // *bytecode.CallSite or *bytecode.GlobalSite
	x     runtime.Value
	field string
}

// keepOperand records the operand of site. The operands of one statement
// may hold several such sites, so each keeps its own.
func (f *frame) keepOperand(site any, x runtime.Value, field string) {
	for i := range f.kept {
		if f.kept[i].site == site {
			f.kept[i].x = x
			return
		}
	}
	f.kept = append(f.kept, keptOperand{site, x, field})
}

// keptOperand is the operand site read last; zero when it read none.
func (f *frame) keptOperand(site any) keptOperand {
	for _, k := range f.kept {
		if k.site == site {
			return k
		}
	}
	return keptOperand{}
}

// namedContainerTyp is x's type when that is a named one an unnamed value
// assigns to without a conversion; nil for any other value.
func (v *VM) namedContainerTyp(x runtime.Value) *runtime.TypeDef {
	td := declaredTag(x)
	var host hostbridge.Type
	if gv, ok := x.(*runtime.GoValue); ok {
		host = hostbridge.TypeOf(gv.V)
	} else if td != nil && td.HostNew == nil {
		host = td.HostIdent // a nil net.IP names its type only
	}
	if host != nil {
		return v.hostContainerTyp(host)
	}
	return v.containerTyp(td)
}

// hostContainerTyp is the typedef of host when that is a named slice or
// map, and nil otherwise. A host func or struct keeps the loose store
// rules: the type made up for it here is not the one its package binds.
func (v *VM) hostContainerTyp(host hostbridge.Type) *runtime.TypeDef {
	if k := host.Kind(); host.Name() == "" || k != hostbridge.KindSlice && k != hostbridge.KindMap {
		return nil
	}
	return v.containerTyp(v.hostTypedefOf(host))
}

// containerTyp is td when its underlying type is one an unnamed value may
// have, and nil otherwise.
func (v *VM) containerTyp(td *runtime.TypeDef) *runtime.TypeDef {
	if td == nil {
		return nil
	}
	switch runtime.NilKind(v.peelNamed(td)) {
	case runtime.KindSlice, runtime.KindMap, runtime.KindChan, runtime.KindFunc, runtime.KindStruct:
		return td
	}
	return nil
}

// concreteResult reports whether the signature of fn declares result i with
// a type that is known and no interface.
func (v *VM) concreteResult(fn runtime.Value, i int) bool {
	fn = runtime.Unwrap(fn)
	if b, ok := fn.(*runtime.BuiltinFunc); ok {
		var ft hostbridge.Type
		if b.Method != nil {
			ft = b.Method.Type
		} else {
			ft = hostbridge.TypeOf(b.Target)
		}
		return ft != nil && ft.Kind() == hostbridge.KindFunc && i < ft.NumOut() &&
			ft.Out(i).Kind() != hostbridge.KindInterface
	}
	sig, pkg, file, binds := runtime.FuncSigOf(fn)
	if sig == nil {
		return false
	}
	results := sigExprs(sig.Results)
	if i >= len(results) {
		return false
	}
	td, err := v.H.ResolveType(&runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}, results[i])
	if err != nil || td == nil {
		return false
	}
	return v.peelNamed(td).Kind != runtime.KindInterface
}

// fieldContainerTyp is the declared type of the field x.name selects,
// when that is a named container type; nil for any other field and for a
// method. As in Go, the shallowest member wins, and each embedded type
// counts once.
func (v *VM) fieldContainerTyp(x runtime.Value, name string) *runtime.TypeDef {
	level := []runtime.Value{x}
	seen := map[*runtime.TypeDef]bool{}
	var host hostbridge.Type // the shallowest field found below a host embed
	hostDepth := -1
	for depth := 0; len(level) > 0 && (hostDepth < 0 || depth < hostDepth); depth++ {
		var next []runtime.Value
		for _, x := range level {
			s := runtime.StructOf(x)
			if s == nil {
				ft, inner := hostbridge.FieldTypeOf(x, name)
				if inner >= 0 && (hostDepth < 0 || depth+inner < hostDepth) {
					host, hostDepth = ft, depth+inner
				}
				continue
			}
			if s.Def == nil || seen[s.Def] {
				continue
			}
			seen[s.Def] = true
			if s.Def.Methods[name] != nil {
				return nil
			}
			fts := v.fieldTypedefs(s.Def)
			if i := slices.Index(s.Def.Fields, name); i >= 0 {
				if i < len(fts) && tagIsNamed(fts[i]) {
					return v.containerTyp(fts[i])
				}
				return nil
			}
			for _, i := range s.Def.EmbedIdx {
				if i >= len(s.Fields) || i >= len(fts) || fts[i] == nil {
					continue
				}
				if v.peelNamed(fts[i]).Kind == runtime.KindInterface {
					continue // promotes methods only
				}
				next = append(next, s.Fields[i])
			}
		}
		if hostDepth == depth {
			break
		}
		level = next
	}
	if host == nil {
		return nil
	}
	return v.hostContainerTyp(host)
}
