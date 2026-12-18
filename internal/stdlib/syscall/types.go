package syscall

import (
	"go/ast"
	"syscall"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// errnoTyp binds like time.Weekday — a named basic typedef whose
// HostScalar makes conversions box host errnos that print via their
// Error method.
func errnoTyp() *runtime.TypeDef {
	return &runtime.TypeDef{Name: "syscall.Errno", Kind: runtime.KindNamedBasic,
		Anon: ast.NewIdent("uintptr"), HostScalar: syscall.Errno(0)}
}

// sysProcAttrTyp is a host struct: scripts fill exported fields and
// os/exec passes the same value through.
func sysProcAttrTyp() *runtime.TypeDef {
	return stdlib.HostType("syscall.SysProcAttr", func() any { return &syscall.SysProcAttr{} })
}
