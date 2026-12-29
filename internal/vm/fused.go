package vm

import (
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// fusedBinary runs an OpBinary together with the loads of its operands that
// ins stands for, and with an OpJumpFalse that follows it.
func (v *VM) fusedBinary(f *frame, code []bytecode.Instruction, ins *bytecode.Instruction) {
	var a, b runtime.Value
	onStack := false
	isSmall := false
	switch ins.Op {
	case bytecode.OpLocalLocalBinary:
		a, b = f.localVal(int(ins.A)), f.localVal(int(code[f.ip].A))
		f.ip++
	case bytecode.OpLocalConstBinary:
		a, isSmall = f.localVal(int(ins.A)), ins.B != 0
		if !isSmall {
			b = f.ch.Consts[code[f.ip].A]
		}
		f.ip++
	case bytecode.OpLocalBinary:
		a, b, onStack = f.stack[f.sp-1], f.localVal(int(ins.A)), true
	default: // OpConstBinary
		a, isSmall, onStack = f.stack[f.sp-1], ins.B != 0, true
		if !isSmall {
			b = f.ch.Consts[ins.A]
		}
	}
	bin := &code[f.ip]
	f.ip++ // as if OpBinary had been fetched, for the position of an error
	op := bytecode.BinOp(bin.A)

	x, xInt := a.(int64)
	y := int64(ins.C)
	yInt := isSmall
	if xInt && !isSmall {
		y, yInt = b.(int64)
	}
	if xInt && yInt {
		if cond, ok := compareInts(op, x, y); ok {
			v.pushCond(f, code, cond, onStack)
			return
		}
	}
	if n, tagged := a.(*runtime.Named); tagged && !xInt {
		if x, isInt := n.V.(int64); isInt {
			yOK := isSmall
			if m, ok := b.(*runtime.Named); ok && m.Typ == n.Typ {
				y, yOK = m.V.(int64)
			}
			if yOK {
				if kind := v.intKindOf(n.Typ); kind.ok && !kind.wide && (!isSmall || kind.lo <= y && y <= kind.hi) {
					if cond, ok := compareInts(op, x, y); ok {
						v.pushCond(f, code, cond, onStack)
						return
					}
				}
			}
		}
	}
	if isSmall {
		if ins.Op == bytecode.OpLocalConstBinary {
			b = f.ch.Consts[code[f.ip-2].A]
		} else {
			b = f.ch.Consts[ins.A]
		}
	}
	r := v.binaryOpFlags(f, op, a, b, int(bin.B))
	if cond, ok := r.(bool); ok {
		v.pushCond(f, code, cond, onStack)
		return
	}
	if f.ip < len(code) && code[f.ip].Op == bytecode.OpSetLocal {
		if onStack {
			f.pop()
		}
		slot := int(code[f.ip].A)
		f.ip++
		v.assignLocal(f, slot, r)
		return
	}
	if onStack {
		f.stkSet(f.sp-1, r)
	} else {
		f.push(r)
	}
}

// pushCond pushes the result of a comparison, replacing the stack top when
// replace is set. It takes the jump that would pop the result instead, and
// the one that && and || make on a copy of their left operand.
func (v *VM) pushCond(f *frame, code []bytecode.Instruction, cond, replace bool) {
	if replace {
		f.pop()
	}
	ip := f.ip
	for ip < len(code) {
		switch op := code[ip].Op; op {
		case bytecode.OpJumpFalse, bytecode.OpJumpTrue:
			f.ip = ip + 1
			if cond == (op == bytecode.OpJumpTrue) {
				f.ip = int(code[ip].A)
			}
			return
		case bytecode.OpCaseTrue:
			if !cond {
				f.ip = ip + 1
				return
			}
		case bytecode.OpDup:
			// OpDup, jump over the right operand, OpPop
			if ip+2 >= len(code) || code[ip+2].Op != bytecode.OpPop {
				break
			}
			jump := code[ip+1].Op
			if jump != bytecode.OpJumpFalse && jump != bytecode.OpJumpTrue {
				break
			}
			if cond != (jump == bytecode.OpJumpTrue) {
				f.ip = ip + 3
				return
			}
			ip = int(code[ip+1].A)
			continue
		}
		break
	}
	f.ip = ip
	f.push(cond)
}

// fusedIndex runs a[i] for a local variable i, and for a local a unless it
// is on the stack. An operand that is no container leaves the instructions
// after ins to do it.
func (v *VM) fusedIndex(f *frame, code []bytecode.Instruction, ins *bytecode.Instruction) {
	onStack := ins.Op == bytecode.OpLocalIndex
	x := f.localVal(int(ins.A))
	base := x
	if onStack {
		base = f.stack[f.sp-1]
	}
	if dv, ok := runtime.Deref(base); ok {
		base = dv
	}
	switch base.(type) {
	case *runtime.Slice, *runtime.Map, *runtime.Named, string:
	default:
		f.push(x)
		return
	}
	if onStack {
		f.ip++
		f.stkSet(f.sp-1, v.index(f, base, x))
		return
	}
	i := f.localVal(int(code[f.ip].A))
	f.ip += 2
	f.push(v.index(f, base, i))
}

func compareInts(op bytecode.BinOp, x, y int64) (res, ok bool) {
	switch op {
	case bytecode.BinEql:
		return x == y, true
	case bytecode.BinNeq:
		return x != y, true
	case bytecode.BinLss:
		return x < y, true
	case bytecode.BinLeq:
		return x <= y, true
	case bytecode.BinGtr:
		return x > y, true
	case bytecode.BinGeq:
		return x >= y, true
	}
	return false, false
}

// fusedCoerce runs OpGlobal or OpConst, OpLocalType and OpCoerce or
// OpCoerceTop as one when the name is known to be a type and the function has no type arguments,
// which OpLocalType would add. It reports whether it did.
func (v *VM) fusedCoerce(f *frame, code []bytecode.Instruction, ins *bytecode.Instruction) bool {
	if f.fn == nil || len(f.fn.Binds) != 0 {
		return false
	}
	var td *runtime.TypeDef
	if ins.Op == bytecode.OpConstCoerce {
		td = f.ch.Consts[ins.A].(*runtime.TypeDef)
	} else {
		s, _ := f.ch.Sites[ins.C].Cache.Load().(*globalSlot)
		if s == nil || s.env != f.fn.Pkg.Globals || s.gen != s.env.Gen() || s.cell != nil {
			return false
		}
		var ok bool
		if td, ok = s.val.(*runtime.TypeDef); !ok {
			return false
		}
	}
	c := &code[f.ip+1]
	f.ip += 2
	if c.Op == bytecode.OpCoerceTop {
		x := f.stack[f.sp-1]
		if !storedAsIs(x, td) {
			f.stkSet(f.sp-1, v.coerce(f, x, td))
		}
	} else {
		v.coerceLocal(f, c, td)
	}
	return true
}

// coerceLocal is OpCoerce with its typedef popped.
func (v *VM) coerceLocal(f *frame, ins *bytecode.Instruction, td *runtime.TypeDef) {
	slot := int(ins.A)
	if f.vpack != nil && f.localVal(slot) == runtime.Value(f.vpack) {
		v.coerceVarPack(f, f.vpack, td)
		f.vpack = nil
	}
	if c, boxed := f.boxedCell(slot); boxed {
		c.Elem = v.coerceStore(f, c.Elem, td, ins.B == 0)
		c.Typ = td // future stores into this cell coerce the same way
		return
	}
	if x := f.locals[slot]; !storedAsIs(x, td) {
		f.locals[slot] = v.coerceStore(f, x, td, ins.B == 0)
	}
	f.ltyps[slot] = td
}
