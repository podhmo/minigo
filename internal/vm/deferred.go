package vm

import (
	"fmt"
	"go/ast"
	"sync"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// deferredBox caches one CallSite resolution outcome: the typedef or
// constness answer on success, or the failure the next execution
// re-raises.
type deferredBox struct {
	td   *runtime.TypeDef
	cnst bool
	// untyped marks a DeferredValueTyp answer whose resolved value is
	// an untyped constant — the gate treats it as adopting when the
	// site's mask marks the operand maybe-untyped.
	untyped bool
	err     error
}

// deferredCache is a CallSite's memo. A chunk is shared across a
// generic function's instantiations (Function.WithBinds copies the
// descriptor, not the code), so a site whose context comes from the
// running frame is keyed by its instantiation binds; a site with a
// producer-pinned context caches under the empty key.
type deferredCache struct {
	mu    sync.Mutex
	byKey map[string]*deferredBox
}

// deferredType answers a deferred fact (M4-7): the compiler emitted a
// CallSite instead of a typedef when the question needed AllowIndex. The
// resolution context is the site's own Ctx when the producer pinned one,
// else the running frame's package, file and instantiation binds — the
// same context the compiler resolved against.
func (v *VM) deferredType(f *frame, site *bytecode.CallSite) (*runtime.TypeDef, error) {
	return v.deferredResolve(f, site, func(ctx *runtime.TypeDef) *deferredBox {
		b := &deferredBox{}
		switch {
		case v.H.DeferredType != nil:
			b.td, b.err = v.H.DeferredType(site, ctx)
		case v.H.ResolveType != nil:
			b.td, b.err = v.H.ResolveType(ctx, site.Expr)
		default:
			b.err = fmt.Errorf("OpDeferredTyp: no DeferredType hook")
		}
		return b
	})
}

func (v *VM) deferredResolve(f *frame, site *bytecode.CallSite, resolve func(ctx *runtime.TypeDef) *deferredBox) (*runtime.TypeDef, error) {
	b, _ := v.deferredResolve3(f, site, resolve)
	return b.td, b.err
}

func (v *VM) deferredResolve3(f *frame, site *bytecode.CallSite, resolve func(ctx *runtime.TypeDef) *deferredBox) (*deferredBox, error) {
	ctx, pinned := site.Ctx.(*runtime.TypeDef)
	key, cacheable := "", true
	if !pinned {
		ctx = &runtime.TypeDef{Pkg: f.fn.Pkg, File: site.File, Binds: f.fn.Binds}
		if len(ctx.Binds) > 0 {
			if key, cacheable = v.instBindsKey(ctx.Binds); !cacheable {
				// a bind without a type identity can't key the memo —
				// resolving per call beats answering for the wrong
				// instantiation.
				key = ""
			}
		}
	}
	if !cacheable {
		return resolve(ctx), nil
	}
	c, _ := site.Cache.Load().(*deferredCache)
	if c == nil {
		c = &deferredCache{byKey: map[string]*deferredBox{}}
		// a lost install race leaves an equivalent cache; the losing
		// goroutine resolves once more and stores under the winner.
		site.Cache.Store(c)
	}
	c.mu.Lock()
	b := c.byKey[key]
	c.mu.Unlock()
	if b == nil {
		b = resolve(ctx)
		c.mu.Lock()
		if prev := c.byKey[key]; prev != nil {
			b = prev
		} else {
			c.byKey[key] = b
		}
		c.mu.Unlock()
	}
	return b, b.err
}

// deferredConst answers an OpConstExpr site: is the site's expression a
// constant expression under the site's context.
func (v *VM) deferredConst(f *frame, site *bytecode.CallSite) (bool, error) {
	b, err := v.deferredResolve3(f, site, func(ctx *runtime.TypeDef) *deferredBox {
		b := &deferredBox{}
		if v.H.DeferredConst != nil {
			b.cnst, b.err = v.H.DeferredConst(site, ctx)
		} else {
			b.err = fmt.Errorf("OpConstExpr: no DeferredConst hook")
		}
		return b
	})
	if err != nil {
		return false, err
	}
	return b.cnst, nil
}

// deferredValueTyp answers an OpTypGate value side: the typedef of the
// site's value expression (`pkg.C` -> the member's declared type).
func (v *VM) deferredValueTyp(f *frame, site *bytecode.CallSite) (*runtime.TypeDef, bool, error) {
	b, err := v.deferredResolve3(f, site, func(ctx *runtime.TypeDef) *deferredBox {
		b := &deferredBox{}
		if v.H.DeferredValueTyp != nil {
			b.td, b.untyped, b.err = v.H.DeferredValueTyp(site, ctx)
		}
		return b
	})
	if err != nil {
		return nil, false, err
	}
	return b.td, b.untyped, nil
}

// typGate answers an OpTypGate: resolve both sides per the value mask
// and trap gc's mismatched-types wording when the two types certainly
// differ (typGateDistinct). A side that resolves to nil stays silent —
// the compile gate only speaks on certainty.
func (v *VM) typGate(f *frame, siteA, siteB *bytecode.CallSite, mask int) {
	resolve := func(site *bytecode.CallSite, asValue bool) (*runtime.TypeDef, bool) {
		var td *runtime.TypeDef
		var untyped bool
		var err error
		if asValue {
			td, untyped, err = v.deferredValueTyp(f, site)
		} else {
			td, err = v.deferredType(f, site)
		}
		if err != nil {
			panic(trapErr(site.Pos, err))
		}
		return td, untyped
	}
	tda, uta := resolve(siteA, mask&1 != 0)
	tdb, utb := resolve(siteB, mask&2 != 0)
	// mask bit2/bit3 mark an operand the compiler could not classify
	// under IndexedOnly; one resolving to an untyped constant adopts
	// the other side and stays out of the gate.
	if mask&4 != 0 && uta {
		tda = nil
	}
	if mask&8 != 0 && utb {
		tdb = nil
	}
	// a `nil` operand resolves to no typedef at all — but it still
	// gates: against a resolved non-nilable named type gc says
	// `mismatched types T and untyped nil`.
	for i, site := range [2]*bytecode.CallSite{siteA, siteB} {
		if mask&(1<<i) == 0 {
			continue
		}
		if id, ok := site.Expr.(*ast.Ident); ok && id.Name == "nil" {
			other := tda
			if i == 0 {
				other = tdb
			}
			if other != nil && other.Name != "" && !v.nilableTypedef(other) {
				f.trap("invalid operation: mismatched types %s and untyped nil", tdNameIn(f.fn.Pkg, other))
			}
		}
	}
	if tda == nil || tdb == nil {
		return
	}
	// an interface-typed operand never mismatches — whether the other
	// side is legal is assignability, which the comparison itself
	// decides (the static gate declines iface operands the same way).
	if v.ifaceTypedef(tda) || v.ifaceTypedef(tdb) {
		return
	}
	if v.typGateDistinct(f, tda, tdb) {
		f.trap("invalid operation: mismatched types %s and %s", v.typGateName(f, tda), v.typGateName(f, tdb))
	}
}

// typGateDistinct reports whether a and b are certainly not comparable:
// two different named types, pointers to such types, or a pointer and a
// type that cannot be one. Other unnamed types report false.
func (v *VM) typGateDistinct(f *frame, a, b *runtime.TypeDef) bool {
	// a `type A = B` alias operand is the target type itself —
	// `var m os.FileMode` compares equal to an `fs.FileMode`
	// value, like gc.
	a, b = v.peelAlias(a), v.peelAlias(b)
	pa, pb := unnamedPointer(a), unnamedPointer(b)
	switch {
	case pa && pb:
		ea, eb := v.elemTypedef(f, a), v.elemTypedef(f, b)
		return ea != nil && eb != nil && v.typGateDistinct(f, ea, eb)
	case pa:
		return v.knownNonPointer(b)
	case pb:
		return v.knownNonPointer(a)
	}
	return a.Name != "" && b.Name != "" && !v.sameTypeDef(a, b)
}

func unnamedPointer(td *runtime.TypeDef) bool {
	return td.Kind == runtime.KindPointer && td.Name == ""
}

// knownNonPointer reports whether td is a predeclared basic type or a
// source struct, or is defined over one. The underlying type of a bound
// type may be unknown, so such a type reports false.
func (v *VM) knownNonPointer(td *runtime.TypeDef) bool {
	u := v.peelNamed(td)
	return u.Pkg == nil && runtime.BasicTypedef(u.Name) != nil ||
		u.Kind == runtime.KindStruct && u.HostNew == nil && u.Spec != nil
}

// typGateName spells td for the trap, with the package of a pointer's base.
func (v *VM) typGateName(f *frame, td *runtime.TypeDef) string {
	if unnamedPointer(td) {
		if et := v.elemTypedef(f, td); et != nil {
			return "*" + v.typGateName(f, et)
		}
	}
	return tdNameIn(f.fn.Pkg, td)
}

// ifaceTypedef reports whether td's underlying type is an interface.
func (v *VM) ifaceTypedef(td *runtime.TypeDef) bool {
	u := v.peelNamed(td)
	return u != nil && u.Kind == runtime.KindInterface
}

// deferredLitTyp resolves a literal-type deferred fact: the site's Expr
// resolved, then Depth element peels, the map-key typedef when Key, and
// After more element peels — the container an elided literal or a
// literal key actually lands in.
func (v *VM) deferredLitTyp(f *frame, site *bytecode.CallSite) (*runtime.TypeDef, error) {
	td, err := v.deferredType(f, site)
	if err != nil || td == nil {
		return td, err
	}
	for i := 0; i < site.Depth && td != nil; i++ {
		td = v.deferredElem(f, td)
	}
	if site.Key && td != nil {
		td = v.mapKeyTypedef(f, td)
	}
	for i := 0; i < site.After && td != nil; i++ {
		td = v.deferredElem(f, td)
	}
	return td, nil
}

// deferredElem peels one container level; elemTypedef already resolves
// named types to their underlying container first (peelNamed).
func (v *VM) deferredElem(f *frame, td *runtime.TypeDef) *runtime.TypeDef {
	return v.elemTypedef(f, td)
}

// litKeyExprKey answers an OpLitKey's question: whether the resolved
// literal type is a map or an array/slice, where an ident key is a key
// expression — anything else makes the ident a field name.
func (v *VM) litKeyExprKey(f *frame, site *bytecode.CallSite) bool {
	td, err := v.deferredLitTyp(f, site)
	if err != nil {
		panic(trapErr(site.Pos, err))
	}
	for td != nil {
		td = v.peelNamed(td)
		switch td.Kind {
		case runtime.KindMap, runtime.KindSlice, runtime.KindArray:
			return true
		case runtime.KindPointer:
			// an elided `&T` literal reads keys by T's shape.
			td = v.elemTypedef(f, td)
		default:
			return false
		}
	}
	return false
}
