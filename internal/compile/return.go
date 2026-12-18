package compile

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// emitImplicitReturn emits the function body's fallthrough epilogue. Go
// rejects a result-bearing body that can fall off the end; lazy compilation
// reports it as a runtime trap instead. Valid terminating statements never
// reach the trap, so a conservative termination proof is safe: false merely
// leaves an unreachable trap after shapes this helper does not recognize.
func (c *compiler) emitImplicitReturn(fn *runtime.Function, nresults int) {
	if fn.Decl.Body != nil && nresults > 0 && !stmtListTerminates(fn.Decl.Body.List) {
		c.trap(fn.Decl.End(), "missing return")
		return
	}
	c.emit(bytecode.OpReturn, nresults, 0, fn.Decl.End())
}

func stmtListTerminates(list []ast.Stmt) bool {
	for i := len(list) - 1; i >= 0; i-- {
		if _, empty := list[i].(*ast.EmptyStmt); !empty {
			return stmtTerminates(list[i])
		}
	}
	return false
}

func stmtTerminates(st ast.Stmt) bool {
	switch s := st.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BlockStmt:
		return stmtListTerminates(s.List)
	case *ast.LabeledStmt:
		return stmtTerminates(s.Stmt)
	case *ast.IfStmt:
		return s.Else != nil && stmtTerminates(s.Body) && stmtTerminates(s.Else)
	case *ast.ForStmt:
		return s.Cond == nil && !containsBreak(s.Body)
	}
	return false
}

// containsBreak is deliberately conservative: it treats breaks inside nested
// loops and switches as if they belonged to the outer loop. That can leave a
// dead trap after a valid infinite loop, but never accepts a missing return.
func containsBreak(st ast.Stmt) bool {
	found := false
	ast.Inspect(st, func(n ast.Node) bool {
		if found {
			return false
		}
		if br, ok := n.(*ast.BranchStmt); ok && br.Tok == token.BREAK {
			found = true
		}
		return true
	})
	return found
}
