package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/semantics"
)

// trapMissingHostTypeMember handles the one host-type lookup that must
// produce a typedef value at run time: a selector spelling the whole type
// (`var x fmt.T`). Composite type constructors keep their member spelling
// lazy, so unbound implementation types such as *exec.Cmd must not be
// rejected here.
func (c *compiler) trapMissingHostTypeMember(t *ast.SelectorExpr) {
	id, ok := t.X.(*ast.Ident)
	if !ok {
		return
	}
	ref, isPkg := c.importRef(id.Name)
	if !isPkg {
		return
	}
	res := c.askIndexed(ref)
	p := res.Val
	if p == nil || p.Index != nil || p.State() != runtime.Ready {
		return
	}
	if c.selMember(ref, t.Sel.Name).Kind == semantics.Missing {
		c.trapUndefinedTypeMember(t.Pos(), id.Name, t.Sel.Name, p)
	}
}
