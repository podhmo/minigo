package vm

import (
	"go/ast"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// keepTyp answers OpKeepTyp: the named type x's variable is declared with,
// or nil when x carries no named container type or the bind may be
// interface-typed (such a variable holds any type later).
func (v *VM) keepTyp(f *frame, x runtime.Value, ins bytecode.Instruction) *runtime.TypeDef {
	switch ins.B {
	case bytecode.KeepField:
		base := f.keptOperand(f.ch.Sites[ins.C])
		return v.fieldContainerTyp(base.x, base.field)
	case bytecode.KeepElem:
		return v.keepable(v.elementTyp(f.keptOperand(f.ch.Sites[ins.C]).x))
	case bytecode.KeepPointee:
		return v.keepable(v.pointeeTyp(f.keptOperand(f.ch.Sites[ins.C]).x))
	case bytecode.KeepRangeKey, bytecode.KeepRangeElem:
		it, _ := f.localVal(int(ins.C)).(*runtime.Iterator)
		if it == nil {
			return nil
		}
		if it.Kind == 'f' {
			return v.keepable(v.yieldTyp(it.Fn, int(bytecode.KeepRangeKey-ins.B)))
		}
		if ins.B == bytecode.KeepRangeElem || it.Kind == 'c' {
			return v.keepable(v.elementTyp(it.Coll))
		}
		return nil
	}
	if ins.B == bytecode.KeepSubject {
		if td := f.localTyp(int(ins.C)); td != nil {
			return td
		}
		return unknownIface // or it could not be switched on
	}
	td := v.namedContainerTyp(x)
	if ins.B > 0 {
		// the result may be an interface, which the variable then keeps
		// however plain the value in it is now
		res := v.declaredResult(f.keptOperand(f.ch.CallSites[ins.C]).x, int(ins.B)-1)
		if res == nil || v.peelNamed(res).Kind == runtime.KindInterface {
			return res
		}
		if td == nil {
			// an unnamed result, which a named value stored later becomes
			return v.containerTyp(res)
		}
		return td
	}
	if td == nil {
		return nil
	}
	if ins.C > 0 {
		name := f.ch.Consts[ins.C-1].(string)
		if td.Name[strings.LastIndexByte(td.Name, '.')+1:] != name {
			return nil
		}
	}
	return td
}

// keepable is td when a variable must be told that it has this type: an
// interface, which holds values of any type later, or a container, which a
// value of another type with the same underlying one converts to.
func (v *VM) keepable(td *runtime.TypeDef) *runtime.TypeDef {
	if td == nil || v.peelNamed(td).Kind == runtime.KindInterface {
		return td
	}
	return v.containerTyp(td)
}

// elementTyp is the declared element type of the slice, array, map or
// channel x, or of the array x points to; nil when it is not known.
func (v *VM) elementTyp(x runtime.Value) *runtime.TypeDef {
	var td *runtime.TypeDef
	switch c := x.(type) {
	case *runtime.Named:
		if et := v.elementTyp(c.V); et != nil {
			return et
		}
		td = c.Typ
	case *runtime.Slice:
		td = c.Typ
	case *runtime.Map:
		td = c.Typ
	case *runtime.Chan:
		td = c.Typ
	case *runtime.TypedNil:
		td = c.Typ
	case *runtime.GoValue:
		switch t := hostbridge.TypeOf(c.V); t.Kind() {
		case hostbridge.KindSlice, hostbridge.KindArray, hostbridge.KindMap, hostbridge.KindChan:
			if t.Elem().Kind() == hostbridge.KindInterface {
				return v.hostIfaceTyp(t.Elem())
			}
		}
		return nil
	default:
		if dv, ok := runtime.Deref(x); ok {
			return v.elementTyp(dv)
		}
	}
	if td == nil {
		return nil
	}
	et, err := v.H.ElemOf(v.peelNamed(td))
	if err != nil {
		return nil
	}
	return et
}

// pointeeTyp is the declared type of the variable x points to, nil when it
// is not known.
func (v *VM) pointeeTyp(x runtime.Value) *runtime.TypeDef {
	switch p := runtime.Unwrap(x).(type) {
	case *runtime.Cell:
		return p.DeclaredTyp()
	case *runtime.IndexRef:
		return v.elementTyp(p.Base)
	case *runtime.FieldRef:
		if st, i, ok := p.Find(); ok && st.Def != nil {
			if fts := v.fieldTypedefs(st.Def); i < len(fts) {
				return fts[i]
			}
		}
		return v.fieldDeclTyp(p.Base, p.Name)
	}
	return nil
}

// yieldTyp is the type of parameter i of the yield function that the
// producer fn of a range loop takes, nil when it is not known.
func (v *VM) yieldTyp(fn runtime.Value, i int) *runtime.TypeDef {
	sig, pkg, file, binds := runtime.FuncSigOf(runtime.Unwrap(fn))
	if sig == nil || sig.Params == nil || len(sig.Params.List) != 1 {
		return nil
	}
	yield, ok := ast.Unparen(sig.Params.List[0].Type).(*ast.FuncType)
	if !ok {
		return nil
	}
	return v.sigTyp(fieldExpr(yield.Params, i), pkg, file, binds)
}

// keptOperand is what one site read its value from: the function a KeepFn
// call site called, the base and name of a member OpSelect read, or the
// container or pointer an element was read from.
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

// hostContainerTyp is the typedef of host when that is a named array,
// slice or map, and nil otherwise. A host func or struct keeps the loose
// store rules: the type made up for it here is not the one its package binds.
func (v *VM) hostContainerTyp(host hostbridge.Type) *runtime.TypeDef {
	if k := host.Kind(); host.Name() == "" || k != hostbridge.KindSlice && k != hostbridge.KindArray && k != hostbridge.KindMap {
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
	case runtime.KindSlice, runtime.KindArray, runtime.KindMap, runtime.KindChan, runtime.KindFunc, runtime.KindStruct:
		return td
	}
	return nil
}

// declaredResult is the type the signature of fn declares for result i, or
// nil when that is not known. A pointer type answers without being resolved:
// most calls return one, and the caller only tells it from an interface.
func (v *VM) declaredResult(fn runtime.Value, i int) *runtime.TypeDef {
	fn = runtime.Unwrap(fn)
	if b, ok := fn.(*runtime.BuiltinFunc); ok {
		var ft hostbridge.Type
		if b.Method != nil {
			ft = b.Method.Type
		} else {
			ft = hostbridge.TypeOf(b.Target)
		}
		if ft == nil || ft.Kind() != hostbridge.KindFunc || i >= ft.NumOut() {
			return nil
		}
		if hostbridge.IfaceResult(ft, i) {
			return v.hostIfaceTyp(ft.Out(i))
		}
		return hostResult
	}
	sig, pkg, file, binds := runtime.FuncSigOf(fn)
	if sig == nil {
		return nil
	}
	te := fieldExpr(sig.Results, i)
	if te == nil {
		return nil
	}
	if _, ptr := ast.Unparen(te).(*ast.StarExpr); ptr {
		return pointerResult
	}
	var owner *runtime.Function
	switch x := fn.(type) {
	case *runtime.Function:
		owner = x
	case *runtime.Closure:
		owner = x.Fn
	case *runtime.BoundMethod:
		owner = x.Fn
	}
	if owner == nil {
		return v.sigTyp(te, pkg, file, binds)
	}
	n := runtime.FieldListLen(sig.Results)
	var envGen uint64
	if pkg != nil && pkg.Globals != nil {
		envGen = pkg.Globals.Gen()
	}
	methodEpoch := runtime.MethodSetEpoch()
	if td, ok := owner.CachedResultType(i, n, pkg, envGen, methodEpoch); ok {
		return td
	}
	td, err := v.H.ResolveType(&runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}, te)
	if err != nil {
		return nil
	}
	if methodEpoch == runtime.MethodSetEpoch() && (pkg == nil || pkg.Globals == nil || envGen == pkg.Globals.Gen()) {
		owner.StoreResultType(i, n, pkg, envGen, methodEpoch, td)
	}
	return td
}

// sigTyp is the type that te spells in a signature declared in file of pkg.
func (v *VM) sigTyp(te ast.Expr, pkg *runtime.Package, file *syntax.File, binds map[string]runtime.Value) *runtime.TypeDef {
	if te == nil {
		return nil
	}
	if td := plainSigTyp(te, pkg, binds); td != nil {
		return td
	}
	td, err := v.H.ResolveType(&runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}, te)
	if err != nil {
		return nil
	}
	return td
}

// plainSigTyp is sigTyp for a pointer, a type parameter or a basic type,
// which need no resolver, and nil for any other type.
func plainSigTyp(te ast.Expr, pkg *runtime.Package, binds map[string]runtime.Value) *runtime.TypeDef {
	switch t := ast.Unparen(te).(type) {
	case *ast.StarExpr:
		return pointerResult
	case *ast.Ident:
		if td, ok := binds[t.Name].(*runtime.TypeDef); ok {
			return td
		}
		if td := runtime.BasicTypedef(t.Name); td != nil && !runtime.DeclaresType(pkg, t.Name) {
			return td
		}
	}
	return nil
}

// fieldExpr is the type expression of parameter or result i of fl, nil when
// it has none.
func fieldExpr(fl *ast.FieldList, i int) ast.Expr {
	if fl == nil {
		return nil
	}
	for _, f := range fl.List {
		if i -= max(len(f.Names), 1); i < 0 {
			return f.Type
		}
	}
	return nil
}

// pointerResult stands for any pointer type in the answer of declaredResult
// and hostResult for any host type that is no interface, since the caller only
// tells those from an interface. unknownIface is an interface type of which
// nothing else is known.
var (
	pointerResult = &runtime.TypeDef{Kind: runtime.KindPointer}
	hostResult    = &runtime.TypeDef{Kind: runtime.KindNamedBasic}
	anyResult     = &runtime.TypeDef{Kind: runtime.KindInterface}
	unknownIface  = &runtime.TypeDef{Kind: runtime.KindInterface}
)

// hostIfaceTyp is the typedef of the host interface type rt: the one its
// package binds or declares, or one made up under the same name when the
// package is not loaded.
func (v *VM) hostIfaceTyp(rt hostbridge.Type) *runtime.TypeDef {
	switch {
	case rt == hostbridge.ErrorType:
		return v.builtinTypedef("error")
	case rt.Name() == "" && rt.NumMethod() == 0:
		return anyResult
	case rt.Name() == "" || hostbridge.EngineType(rt):
		return unknownIface
	}
	if td := v.hostIfaces[rt]; td != nil {
		return td
	}
	var td *runtime.TypeDef
	if v.H.HostTwin != nil {
		td = v.H.HostTwin(rt)
	}
	if td == nil {
		td = hostbridge.InterfaceTyp(rt.PkgPath()+"."+rt.Name(), rt)
	}
	if v.hostIfaces == nil {
		v.hostIfaces = map[hostbridge.Type]*runtime.TypeDef{}
	}
	v.hostIfaces[rt] = td
	return td
}

// fieldContainerTyp is the declared type of the field x.name selects, when
// that is a named container type or an interface; nil for any other member.
func (v *VM) fieldContainerTyp(x runtime.Value, name string) *runtime.TypeDef {
	return v.keepable(v.fieldDeclTyp(x, name))
}

// fieldDeclTyp is the declared type of the field x.name selects; nil for a
// method and when it is not known. As in Go, the shallowest member wins, and
// each embedded type counts once.
func (v *VM) fieldDeclTyp(x runtime.Value, name string) *runtime.TypeDef {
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
				if i < len(fts) {
					return fts[i]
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
	if host.Kind() == hostbridge.KindInterface {
		return v.hostIfaceTyp(host)
	}
	return v.hostContainerTyp(host)
}

// sameIface reports whether the interface typedefs a and b, no aliases, are
// one type. One of them may be made up by hostIfaceTyp.
func (v *VM) sameIface(a, b *runtime.TypeDef) bool {
	if a.HostIface != nil && (a.HostIface == b.HostIface || v.hostTypedefIs(a.HostIface, b)) {
		return true
	}
	if e := v.builtinTypedef("error"); (a == e) != (b == e) {
		return false // interface{ Error() string } is another type
	}
	return v.sigTypEq(a, b)
}
