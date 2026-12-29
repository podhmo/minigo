// Package forms mentions surface once per syntactic form, one function per
// form, so that each run shows how far that form alone takes surface.
package forms

import (
	"unsafe"

	"github.com/podhmo/minigo/testdata/lazypin/depa"
	"github.com/podhmo/minigo/testdata/lazypin/surface"
)

// Mentions behind control flow: the zero argument keeps execution away from
// surface, true or 1 reaches it.

func AndSkips(c bool) bool { return c && surface.Get() > 0 }

func OrSkips(c bool) bool { return !c || surface.Get() > 0 }

func SwitchCase(n int) int {
	switch n {
	case 0:
		return 1
	case 1:
		return surface.Get()
	}
	return 2
}

func SwitchLaterCaseExpr(n int) int {
	switch n {
	case 0:
		return 1
	case surface.Get():
		return 2
	}
	return 3
}

func LoopBody(n int) int {
	for i := 0; i < n; i++ {
		surface.Get()
	}
	return 1
}

func RangeBody(n int) int {
	for range n {
		surface.Get()
	}
	return 1
}

func AfterReturn(c bool) int {
	if !c {
		return 1
	}
	defer surface.Get()
	return 2
}

func Closure(c bool) int {
	f := func() int { return surface.Get() }
	if c {
		return f()
	}
	return 1
}

func ClosureArg(c bool) int {
	f := func() int { return pass(surface.Touched) }
	if c {
		return f()
	}
	return 1
}

func pass(n int) int { return n }

func SelectCase(c bool) int {
	ch := make(chan int, 1)
	if c {
		ch <- 1
	}
	select {
	case <-ch:
		return surface.Get()
	default:
		return 1
	}
}

func AfterPanic(c bool) (n int) {
	defer func() { recover(); n = 1 }()
	if !c {
		panic("x")
	}
	return surface.Get()
}

func BranchConst(c bool) int {
	if c {
		return surface.N
	}
	return 1
}

func BranchType(c bool) int {
	if c {
		var t surface.T
		return t.X
	}
	return 1
}

func BranchLit(c bool) int {
	if c {
		return surface.T{X: 1}.M()
	}
	return 1
}

func BranchGeneric(c bool) int {
	if c {
		return surface.Id[int](1)
	}
	return 1
}

func BranchGenericInfer(c bool) int {
	if c {
		return surface.Id(1)
	}
	return 1
}

func BranchInferred(c bool) int {
	if c {
		x := surface.Touched
		y := x + 1
		return y
	}
	return 1
}

func BranchArrayLen(c bool) int {
	if c {
		var a [surface.N]int
		return len(a)
	}
	return 1
}

func BranchAssert(c bool) int {
	var v any = 1
	if c {
		_, ok := v.(surface.I)
		if ok {
			return 2
		}
	}
	return 1
}

// Mentions that the executed code passes by without needing the type.

func TypeSwitchEarlier() int {
	var v any = 1
	switch v.(type) {
	case int:
		return 1
	case surface.T:
		return 2
	}
	return 3
}

func sigOnly(t *surface.T) int { return 1 }

func SigNil() int { return sigOnly(nil) }

func sigUnused(n int, t ...surface.T) int { return n }

func SigVariadic() int { return sigUnused(1) }

type holder struct {
	A int
	P *surface.T
}

func FieldOther() int {
	var h holder
	h.A = 1
	return h.A
}

type valueHolder struct {
	A int
	T surface.T
}

func FieldValueOther() int {
	h := valueHolder{A: 1}
	return h.A
}

type rcv struct{ n int }

func (r rcv) Used() int { return r.n }

func (r rcv) Unused() int { return surface.Get() }

func (r rcv) Sig(surface.T) int { return 0 }

func MethodSibling() int { return rcv{1}.Used() }

type usedI interface{ Used() int }

func MethodSiblingIface() int {
	var i usedI = rcv{1}
	return i.Used()
}

// Only the type is needed: surface is indexed, never initialized.

func New() int { return new(surface.T).X }

func Lit() int { return surface.T{X: 5}.X }

func PtrLit() int { return (&surface.T{X: 5}).X }

func Slice() int { return len(make([]surface.T, 2)) }

func SliceLit() int { return []surface.T{{X: 4}}[0].X }

func Map() int { return len(map[string]surface.T{"a": {X: 1}}) }

func MapPtr() int { return map[string]*surface.T{"a": {X: 6}}["a"].X }

func Chan() int { return cap(make(chan surface.T, 2)) }

func Array() int { var a [2]surface.T; return a[1].X }

func NilPtr() bool { var p *surface.T; return p == nil }

func NilIface() bool { var i surface.I; return i == nil }

func Assert() bool { var v any = 1; _, ok := v.(surface.T); return ok }

func AssertI() bool { var v any = 1; _, ok := v.(surface.I); return ok }

func TypeSwitch() int {
	var v any = "s"
	switch v.(type) {
	case surface.T:
		return 1
	case *surface.T, surface.I:
		return 2
	}
	return 3
}
func GenericVar() int { var b surface.Box[int]; return b.V }

func GenericLit() int { return surface.Box[int]{V: 3}.V }

func GenericArg() int { return surface.Box[surface.T]{V: surface.T{X: 3}}.V.X }

func local[E any](e E) int { return 1 }

func LocalGeneric() int { return local[surface.T](surface.T{}) }

func LocalGenericInfer() int { return local(surface.T{}) }

func FuncType() bool { var f surface.Fn; return f == nil }

func FuncTypeCall() int {
	var f surface.Fn = func(t surface.T) int { return t.X }
	return f(surface.T{X: 2})
}
func Sizeof() int { return int(unsafe.Sizeof(surface.T{})) }

func SizeofCall() int { return int(unsafe.Sizeof(surface.Get())) }

func LenArr() int { var a [surface.N]int; return len(a) }

func Equal() bool { return surface.T{X: 1} == surface.T{X: 1} }

func ToIface() bool { var i surface.I = surface.T{X: 1}; return i != nil }

func AnyIface() bool { var i any = surface.T{X: 1}; return i != nil }

type def surface.T

func Defined() int { return def{X: 2}.X }

type emb struct{ *surface.T }

func EmbeddedPtr() bool { return emb{}.T == nil }

// A value or a call is needed: surface is initialized first.

func Const() int { return surface.N }

func ConstExpr() int { const c = surface.N + 1; return c }

func FuncValue() bool { f := surface.Get; return f != nil }

func FuncDiscard() int { _ = surface.Get; return 1 }

func GenericFunc() int { return surface.Id(1) }

func MethodCall() int { return surface.T{X: 1}.M() }

func PtrMethodCall() int { return (&surface.T{X: 1}).PM() }

func MethodValue() bool { f := surface.T{X: 1}.M; return f != nil }

func MethodExpr() bool { f := surface.T.M; return f != nil }

func IfaceCall() int { var i surface.I = surface.T{X: 1}; return i.M() }

func Promoted() int { return valueEmb{surface.T{X: 1}}.M() }

func GenericMethod() int { return surface.Box[int]{V: 1}.Get() }

func Addr() bool { return &surface.Touched != nil }

func Assign() int { surface.Touched = 1; return 1 }

func Discard() int { _ = surface.Touched; return 1 }

func Defer() int { defer surface.Get(); return 1 }

type valueEmb struct{ surface.T }

// HoldUncalled takes a function as a value without calling it.
func HoldUncalled() bool { f := depa.Uncalled; return f != nil }
