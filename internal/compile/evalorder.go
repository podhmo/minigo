package compile

import (
	"go/ast"
	"go/token"
	"slices"

	"github.com/podhmo/minigo/internal/runtime"
)

// valueList returns the expressions to emit for a list of values that are
// used together: the results of a return, the right side of an assignment,
// the elements of a struct, array or slice literal. gc runs the calls among
// them first and reads variables afterwards, like for call arguments
// (callArgs), so `x, f(&x)` holds the x that f leaves behind.
func (c *compiler) valueList(es []ast.Expr) []ast.Expr {
	if len(es) < 2 {
		return es
	}
	if subs, ok := c.hoistEagerOps(es, "$val", nil); ok {
		return subs
	}
	return es
}

// outerValues returns the values of the local declaration `var names =
// vals`. Its names are bound one by one, so a value that spells an earlier
// one, which means an outer variable, is evaluated before all of them.
func (c *compiler) outerValues(names []*ast.Ident, vals []ast.Expr) []ast.Expr {
	res := vals
	for i, val := range vals {
		hidden := false
		ast.Inspect(val, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			hidden = hidden || ok && slices.ContainsFunc(names[:i], func(n *ast.Ident) bool { return n.Name == id.Name })
			return !hidden
		})
		if !hidden {
			continue
		}
		res = make([]ast.Expr, len(vals))
		for i, val := range c.valueList(vals) {
			res[i] = val
			if !c.isConstExpr(val) {
				res[i] = &ast.Ident{Name: c.scratch(val, "$val"), NamePos: val.Pos()}
			}
		}
		return res
	}
	return res
}

// assignOperands returns the targets and the values of an assignment to
// emit, targets first. The calls on both sides run before anything else is
// read, so `s[i] = f()` stores at the i and into the s that f leaves behind.
func (c *compiler) assignOperands(lhs, rhs []ast.Expr) (targets, values []ast.Expr) {
	var spreads map[ast.Expr]bool
	if len(lhs) > 1 && len(rhs) == 1 {
		call, ok := ast.Unparen(rhs[0]).(*ast.CallExpr)
		if !ok {
			return lhs, rhs // the ok form of an operation
		}
		spreads = map[ast.Expr]bool{call: true}
	}
	if len(rhs) == 1 && !slices.ContainsFunc(lhs, func(e ast.Expr) bool { return !c.fixedTarget(e) }) {
		return lhs, rhs // nothing on the left to read late
	}
	es := append(append(make([]ast.Expr, 0, len(lhs)+len(rhs)), lhs...), rhs...)
	if subs, ok := c.hoistOps(es, len(lhs), "$val", spreads); ok {
		return subs[:len(lhs)], subs[len(lhs):]
	}
	return lhs, rhs
}

// fixedTarget reports whether the assignment target e means the same
// variable before and after any call that follows it.
func (c *compiler) fixedTarget(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return true
	case *ast.IndexExpr:
		return c.fixedOperand(x.X) && c.fixedOperand(x.Index)
	case *ast.SelectorExpr:
		return c.fixedOperand(x.X)
	case *ast.StarExpr:
		return c.fixedOperand(x.X)
	}
	return false
}

// sliceOperands is valueList for the operands of a slice expression.
func (c *compiler) sliceOperands(x *ast.SliceExpr) *ast.SliceExpr {
	es := []ast.Expr{x.X}
	for _, e := range []ast.Expr{x.Low, x.High, x.Max} {
		if e != nil {
			es = append(es, e)
		}
	}
	subs, ok := c.hoistEagerOps(es, "$val", nil)
	if !ok {
		return x
	}
	res := *x
	for i, e := range []*ast.Expr{&res.X, &res.Low, &res.High, &res.Max} {
		if i == 0 || *e != nil {
			*e, subs = subs[0], subs[1:]
		}
	}
	return &res
}

// lateCallee returns the operand of the callee fun that a call among the
// arguments may change: a function variable, or a receiver that is passed
// by value. It is nil when there is none.
func (c *compiler) lateCallee(fun ast.Expr) ast.Expr {
	switch x := ast.Unparen(fun).(type) {
	case *ast.Ident:
		if !c.fixedOperand(x) {
			return x
		}
	case *ast.SelectorExpr:
		if c.isImportOperand(x.X) || c.fixedOperand(x.X) || len(c.hoistedArgCalls(x.X)) > 0 {
			return nil
		}
		// a pointer receiver binds the variable itself
		if c.selectorBaseNoCell(x.X, x.Sel.Name) && !c.staticOpTyp(x.X).iface {
			return x.X
		}
	}
	return nil
}

// fixedOperand reports whether e has the same value before and after any
// call that follows it in the same expression list.
func (c *compiler) fixedOperand(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.FuncLit:
		return true
	case *ast.Ident:
		if _, local := c.fs.lookupLocal(x.Name); local {
			switch c.looseNames()[x.Name] {
			case tight:
				return true // only the statements of this function set it
			case methodCalled:
				t := c.staticOpTyp(x)
				_, ptr := t.te.(*ast.StarExpr)
				return ptr || t.iface
			}
			return false
		}
		if c.fs.lookupBinding(x.Name) == nil && !c.isPkgVar(x.Name) {
			return true // a function, a type, nil
		}
	}
	return c.isConstExpr(e)
}

// isPkgVar reports whether name, which no local declaration binds, may be a
// variable of the package.
func (c *compiler) isPkgVar(name string) bool {
	if c.pkg == nil || c.pkg.Index == nil {
		return true
	}
	return runtime.ConcreteIndex(c.pkg.Index).Vars[name] != nil
}

// looseness says how a local variable may change other than by an
// assignment to it.
type looseness int

const (
	tight        looseness = iota
	methodCalled           // by a method, if the variable is not a pointer
	shared                 // by a function literal or through a pointer
)

// looseNames returns the looseness of the names in the function's body.
func (c *compiler) looseNames() map[string]looseness {
	if c.loose != nil {
		return c.loose
	}
	c.loose = map[string]looseness{}
	if c.evalBody == nil {
		return c.loose
	}
	note := func(e ast.Expr, how looseness) {
		if id := rootIdent(e); id != nil {
			c.loose[id.Name] = max(c.loose[id.Name], how)
		}
	}
	methods, known := c.methodNames()
	ast.Inspect(c.evalBody, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			ast.Inspect(x, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					c.loose[id.Name] = shared
				}
				return true
			})
			return false
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				note(x.X, shared)
			}
		case *ast.SliceExpr:
			note(x.X, shared) // of an array
		case *ast.SelectorExpr:
			if methods[x.Sel.Name] || !known {
				note(x.X, methodCalled)
			}
		case *ast.CallExpr:
			if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
				note(sel.X, methodCalled)
			}
		}
		return true
	})
	return c.loose
}

// methodNames returns the names of the methods the package declares, and
// false when it is not known.
func (c *compiler) methodNames() (map[string]bool, bool) {
	if c.pkg == nil || c.pkg.Index == nil {
		return nil, false
	}
	names := map[string]bool{}
	for _, td := range runtime.ConcreteIndex(c.pkg.Index).Types {
		for name := range td.Methods {
			names[name] = true
		}
	}
	return names, true
}
