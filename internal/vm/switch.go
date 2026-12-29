package vm

import (
	"sync/atomic"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// maxCaseTable bounds the values that an OpSwitch remembers: from 0 to it,
// which covers bytes, ASCII runes and enumerations.
const maxCaseTable = 1024

// caseTable is where the cases of an OpSwitch lead for a value of the tag.
// The names in the cases may be redeclared, by an embedder that evaluates
// another fragment for one: the table is valid while no env in envs changed.
type caseTable struct {
	typ  *runtime.TypeDef // of the tag, or nil for an int
	envs []envGen
	// to holds the target ip by value, or 0 when it is not known.
	to []atomic.Int32
	// never marks a switch with a case that is not a constant.
	never bool
}

type envGen struct {
	env *runtime.Env
	gen uint64
}

// switching is the value that an OpSwitch did not know. The frame and the ip
// tell the switch from one that a case ran, by initializing a package.
type switching struct {
	f   *frame
	ip  int
	typ *runtime.TypeDef
	x   int64
}

func (t *caseTable) valid(f *frame) bool {
	if t.envs[0].env != f.fn.Pkg.Globals {
		return false
	}
	for _, e := range t.envs {
		if e.env.Gen() != e.gen {
			return false
		}
	}
	return true
}

// switchJump runs an OpSwitch: it jumps to where the cases led for the value
// of the tag before, or leaves the tests that follow to find out.
func (v *VM) switchJump(f *frame, ins *bytecode.Instruction) {
	t, _ := f.ch.Sites[ins.C].Cache.Load().(*caseTable)
	if f.fn == nil || t != nil && t.never {
		v.switching.f = nil
		return
	}
	tag := f.localVal(int(ins.A))
	var typ *runtime.TypeDef
	if n, ok := tag.(*runtime.Named); ok {
		tag, typ = n.V, n.Typ
	}
	x, ok := tag.(int64)
	if !ok || x < 0 || x >= maxCaseTable {
		v.switching.f = nil // a panic may have left it
		return
	}
	if t != nil && t.typ == typ && x < int64(len(t.to)) && t.valid(f) {
		if to := t.to[x].Load(); to != 0 {
			f.ip = int(to)
			return
		}
	}
	v.switching = switching{f: f, ip: f.ip - 1, typ: typ, x: x}
}

// learnCase remembers that the cases of the OpSwitch at ins.B lead to ins.A
// for the value it left to them.
func (v *VM) learnCase(f *frame, ins *bytecode.Instruction) {
	s := v.switching
	if s.f != f || s.ip != int(ins.B) {
		return
	}
	v.switching = switching{}
	site := f.ch.Sites[f.ch.Code[s.ip].C]
	envs, constant, known := constCases(f, s.ip, f.ip-1)
	if !constant {
		site.Cache.Store(&caseTable{never: true})
		return
	}
	if !known {
		return
	}
	t, _ := site.Cache.Load().(*caseTable)
	fresh := t == nil || t.typ != s.typ || !t.valid(f)
	if !fresh {
		// a case behind the ones tested before may name another package
		for _, e := range envs {
			if !t.has(e) {
				fresh = true
			}
		}
	}
	if fresh || s.x >= int64(len(t.to)) {
		size := int64(16)
		for size <= s.x {
			size *= 2
		}
		grown := &caseTable{typ: s.typ, envs: envs, to: make([]atomic.Int32, size)}
		if !fresh {
			grown.envs = t.envs
			for i := range t.to {
				grown.to[i].Store(t.to[i].Load())
			}
		}
		t = grown
		site.Cache.Store(t)
	}
	t.to[s.x].Store(ins.A)
}

func (t *caseTable) has(e envGen) bool {
	for _, x := range t.envs {
		if x == e {
			return true
		}
	}
	return false
}

// constCases walks the tests that ran between the OpSwitch at start and the
// jump at end. constant reports whether they only compared the tag with
// constants, and known whether every name in them has a cached answer, whose
// envs it returns, the package of f first.
func constCases(f *frame, start, end int) (envs []envGen, constant, known bool) {
	code := f.ch.Code
	tag := code[start].A
	own := f.fn.Pkg.Globals
	envs = []envGen{{own, own.Gen()}}
	known = true
	uses := func(s *globalSlot) bool {
		if s.cell != nil && !s.cell.ReadOnly {
			return false // a variable
		}
		e := envGen{s.env, s.gen}
		if s.env.Gen() != s.gen {
			known = false
			return true
		}
		if !(&caseTable{envs: envs}).has(e) {
			envs = append(envs, e)
		}
		return true
	}
	for ip := start + 1; ip < end; {
		ins := &code[ip]
		ip++
		switch ins.Op.Unfused() {
		case bytecode.OpLocal:
			if ins.A != tag {
				return nil, false, false
			}
		case bytecode.OpConst, bytecode.OpBinary, bytecode.OpUnary, bytecode.OpCaseTrue:
		case bytecode.OpJump:
			ip = int(ins.A)
		case bytecode.OpGlobal:
			s, _ := f.ch.Sites[ins.C].Cache.Load().(*globalSlot)
			if s == nil {
				known = false
			} else if !uses(s) {
				return nil, false, false
			}
		case bytecode.OpSelect:
			s, _ := f.ch.Sites[ins.C].Cache.Load().(*selectSlot)
			switch {
			case s == nil:
				known = false
			case s.imp == nil || !uses(s.member):
				return nil, false, false
			}
		default:
			return nil, false, false
		}
	}
	return envs, true, known
}
