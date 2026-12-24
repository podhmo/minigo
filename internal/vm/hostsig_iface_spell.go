package vm

import (
	"go/ast"
	"sort"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// hostReflectSpeller carries the active interface-literal path for one
// reflect spelling. Recursive interface embeddings have no finite flattened
// spelling, so revisiting the literal means the type is unspellable here
// rather than something to unfold forever.
type hostReflectSpeller struct {
	v      *VM
	active map[*ast.InterfaceType]bool
}

func newHostReflectSpeller(v *VM) *hostReflectSpeller {
	return &hostReflectSpeller{v: v, active: map[*ast.InterfaceType]bool{}}
}

// hostReflectTypeSpelling spells a type the way reflect encodes it inside
// an instantiation name, using the engine's interface resolver for embedded
// and unexported interface methods.
func (v *VM) hostReflectTypeSpelling(e ast.Expr, ctx *runtime.TypeDef) string {
	return newHostReflectSpeller(v).typeSpelling(e, ctx)
}

func (s *hostReflectSpeller) typeSpelling(e ast.Expr, ctx *runtime.TypeDef) string {
	return runtime.TypReflectSpellingWithIface(e, ctx, s.ifaceExprSpelling)
}

// ifaceExprSpelling adapts an interface literal nested inside a larger type
// expression to the typedef-shaped spelling channel. The literal borrows the
// declaration context of that outer expression so embedded type references
// resolve through the same imports without loading unrelated ones.
func (s *hostReflectSpeller) ifaceExprSpelling(it *ast.InterfaceType, ctx *runtime.TypeDef) (string, bool) {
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
	return s.ifaceSpelling(td)
}

// hostReflectIfaceSpelling spells an anonymous interface type argument
// the way reflect encodes it inside an instantiation name: the flattened
// method set in sorted order, `interface { M() int; N() string }`.
// Unexported methods carry their declaring package path, as reflect's
// instantiation encoding does. It reports unspellable when a method carries
// no declared signature.
func (v *VM) hostReflectIfaceSpelling(td *runtime.TypeDef) (string, bool) {
	return newHostReflectSpeller(v).ifaceSpelling(td)
}

func (s *hostReflectSpeller) ifaceSpelling(td *runtime.TypeDef) (string, bool) {
	if s.v.H.IfaceSigs == nil || s.v.H.IfaceReqs == nil {
		return "", false
	}
	var node *ast.InterfaceType
	if td != nil {
		node, _ = td.Anon.(*ast.InterfaceType)
	}
	if node != nil {
		if s.active[node] {
			return "", false
		}
		s.active[node] = true
		defer delete(s.active, node)
	}
	sigs, err := s.v.H.IfaceSigs(td)
	if err != nil {
		return "", false
	}
	reqs, err := s.v.H.IfaceReqs(td)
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
	// reflect orders exported interface methods before unexported ones,
	// then by the plain method name; the declaring package qualifier only
	// breaks ties between unexported methods of different packages.
	sort.Slice(keys, func(i, j int) bool {
		in, jn := ifaceReqName(keys[i]), ifaceReqName(keys[j])
		iexp, jexp := ast.IsExported(in), ast.IsExported(jn)
		if iexp != jexp {
			return iexp
		}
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
		x := s.typeSpelling(sig, from)
		if !strings.HasPrefix(x, "func") || strings.Contains(x, "\x00") {
			return "", false
		}
		methods = append(methods, key+strings.TrimPrefix(x, "func"))
	}
	return "interface { " + strings.Join(methods, "; ") + " }", true
}
