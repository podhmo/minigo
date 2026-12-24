package vm

import (
	"go/ast"
	"sort"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// hostReflectTypeSpelling spells a type the way reflect encodes it inside
// an instantiation name, using the engine's interface resolver for embedded
// and unexported interface methods.
func (v *VM) hostReflectTypeSpelling(e ast.Expr, ctx *runtime.TypeDef) string {
	return runtime.TypReflectSpellingWithIface(e, ctx, v.hostReflectIfaceExprSpelling)
}

// hostReflectIfaceExprSpelling adapts an interface literal nested inside a
// larger type expression to the typedef-shaped spelling channel. The literal
// borrows the declaration context of that outer expression so embedded type
// references resolve through the same imports without loading unrelated ones.
func (v *VM) hostReflectIfaceExprSpelling(it *ast.InterfaceType, ctx *runtime.TypeDef) (string, bool) {
	td := &runtime.TypeDef{Anon: it}
	if ctx != nil {
		td.Pkg = ctx.Pkg
		td.File = ctx.File
		td.Binds = ctx.Binds
		td.LocalTypes = ctx.LocalTypes
		td.OuterSpell = ctx.OuterSpell
	}
	if it.Methods != nil {
		runtime.SetInterfaceShape(td, it)
	}
	return v.hostReflectIfaceSpelling(td)
}

// hostReflectIfaceSpelling spells an anonymous interface type argument
// the way reflect encodes it inside an instantiation name: the flattened
// method set in sorted order, `interface { M() int; N() string }`.
// Unexported methods carry their declaring package path, as reflect's
// instantiation encoding does. It reports unspellable when a method carries
// no declared signature.
func (v *VM) hostReflectIfaceSpelling(td *runtime.TypeDef) (string, bool) {
	if v.H.IfaceSigs == nil || v.H.IfaceReqs == nil {
		return "", false
	}
	sigs, err := v.H.IfaceSigs(td)
	if err != nil {
		return "", false
	}
	reqs, err := v.H.IfaceReqs(td)
	if err != nil {
		return "", false
	}
	if len(reqs) == 0 {
		return "interface {}", true
	}
	keys := make([]string, 0, len(reqs))
	for key := range reqs {
		if sigs[key] == nil && sigs[ifaceReqName(key)] == nil {
			return "", false
		}
		keys = append(keys, key)
	}
	// reflect orders interface methods by the plain method name; the
	// declaring package qualifier only breaks ties between unexported
	// methods of different packages.
	sort.Slice(keys, func(i, j int) bool {
		in, jn := ifaceReqName(keys[i]), ifaceReqName(keys[j])
		if in != jn {
			return in < jn
		}
		return keys[i] < keys[j]
	})
	methods := make([]string, 0, len(keys))
	for _, key := range keys {
		fn := sigs[key]
		if fn == nil {
			fn = sigs[ifaceReqName(key)]
		}
		sig, pkg, file, binds := runtime.FuncSigOf(fn)
		if sig == nil {
			return "", false
		}
		from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
		s := v.hostReflectTypeSpelling(sig, from)
		if !strings.HasPrefix(s, "func") || strings.Contains(s, "\x00") {
			return "", false
		}
		methods = append(methods, key+strings.TrimPrefix(s, "func"))
	}
	return "interface { " + strings.Join(methods, "; ") + " }", true
}
