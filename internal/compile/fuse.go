package compile

import (
	"go/constant"
	"math"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// fuse replaces the first instruction of frequent sequences with one that
// does the work of the whole sequence. The others stay where they are and
// keep their operands: the fused instruction reads them, a jump into the
// sequence still finds them, and no position or jump target moves.
func fuse(ch *bytecode.Chunk) {
	code := ch.Code
	is := func(i int, op bytecode.Op) bool { return i < len(code) && code[i].Op == op }
	// a[i] with an identifier index may also instantiate a generic function
	index := func(i int) bool {
		return is(i, bytecode.OpInstantiate) && code[i].A == 1 && code[i].B == 0
	}
	coerce := func(i int) bool {
		return is(i, bytecode.OpLocalType) && (is(i+1, bytecode.OpCoerce) || is(i+1, bytecode.OpCoerceTop))
	}
	for i := 0; i < len(code); i++ {
		ins := &code[i]
		switch ins.Op {
		case bytecode.OpLocal:
			switch {
			case is(i+1, bytecode.OpBinary):
				ins.Op = bytecode.OpLocalBinary
				i++
			case is(i+1, bytecode.OpSelect) && code[i+1].B == 0:
				ins.Op = bytecode.OpLocalSelect
				i++
			case index(i + 1):
				ins.Op = bytecode.OpLocalIndex
				i++
			case is(i+1, bytecode.OpLocal) && index(i+2):
				ins.Op = bytecode.OpLocalLocalIndex
				i += 2
			case is(i+1, bytecode.OpLocal) && is(i+2, bytecode.OpBinary):
				ins.Op = bytecode.OpLocalLocalBinary
				i += 2
			case is(i+1, bytecode.OpConst) && is(i+2, bytecode.OpBinary):
				ins.Op = bytecode.OpLocalConstBinary
				ins.B, ins.C = smallInt(ch.Consts[code[i+1].A])
				i += 2
			}
		case bytecode.OpConst:
			if is(i+1, bytecode.OpBinary) {
				ins.Op = bytecode.OpConstBinary
				ins.B, ins.C = smallInt(ch.Consts[ins.A])
				i++
			} else if _, ok := ch.Consts[ins.A].(*runtime.TypeDef); ok && coerce(i+1) {
				ins.Op = bytecode.OpConstCoerce
				i += 2
			}
		case bytecode.OpGlobal:
			if coerce(i + 1) {
				ins.Op = bytecode.OpGlobalCoerce
				i += 2
			}
		}
	}
}

// smallInt returns the B and C operands of a fused instruction for the
// constant c: 1 and the value when c is an integer constant that fits.
func smallInt(c any) (b, value int32) {
	u, ok := c.(*runtime.UConst)
	if !ok || u.Wrap || len(u.WrapOps) != 0 || u.V.Kind() != constant.Int {
		return 0, -1
	}
	n, exact := constant.Int64Val(u.V)
	if !exact || n < math.MinInt32 || n > math.MaxInt32 {
		return 0, -1
	}
	return 1, int32(n)
}
