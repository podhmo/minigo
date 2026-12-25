package main

import "fmt"

// Defined struct-type chains expose members promoted through the
// underlying struct shape, but not methods declared on the underlying
// named type.
type inner0 struct{}

func (inner0) value() int { return 7 }

type base0 struct{ inner0 }

func (base0) own() int { return 8 }

type wrap0 base0

func FPromotedDirect() int { return wrap0{}.value() }

func FDefinedChainNoBaseMethod() int { return wrap0{}.own() }

// A statically visible promoted method participates in initialization
// dependency ordering even when it is reached through a defined chain.
type inner1 struct{}

func (inner1) read() any { return &later1 }

type base1 struct{ inner1 }
type wrap1 base1

var first1 = f1(wrap1{})
var later1 = 1

func f1(w wrap1) any      { return w.read() }
func FPromotedInit() bool { return first1 != nil }

// Interface dispatch does not statically depend on the concrete method,
// so the package variable's storage must already exist when initialization
// reaches the dynamic call.
type iface2 interface{ read() any }
type impl2 struct{}

func (impl2) read() any { return &later2 }

var first2 = f2(impl2{})
var later2 = 1

func f2(x iface2) any { return x.read() }
func FPreinitAddress() string {
	return fmt.Sprint(first2 != nil, *(first2.(*int)), later2)
}

// A dynamically reached ordinary read observes the variable's typed zero
// as well; only the variable's own initializer can overwrite it.
type impl2v struct{}

func (impl2v) read() any { return later2v }

var first2v = f2(impl2v{})
var later2v = 1

func FPreinitValue() string {
	return fmt.Sprint(first2v, later2v)
}

// Generic substitution must not turn the field read into a dependency on
// the unrelated method other3.read.
var seq3 int

func next3() int { seq3++; return seq3 }

type inner3 struct{ read int }
type outer3 struct{ box3[inner3] }
type other3 struct{}

func (other3) read() int { return later3 }

var first3 = f3(outer3{box3[inner3]{inner3{read: next3()}}})
var later3 = next3()

func f3(o outer3) int { return o.inner.read }
func FGenericFalseDep() string {
	return fmt.Sprint(first3, later3)
}

// The type parameter T declared in types.go must not resolve to the
// package type T in this file.
type T struct{ read int }
type inner4 struct{}

func (inner4) read() any { return &later4 }

var first4 = f4(outer4{})
var later4 = 1

func f4(o outer4) any          { return o.inner.read() }
func FGenericMissingDep() bool { return first4 != nil }

// The substituted receiver must also order the method body's value
// dependency: without file-correct generic resolution, later5 is still
// zero when first5 is initialized.
type inner5 struct{}

func (inner5) read() int { return later5 }

var first5 = f5(outer5{})
var later5 = 1

func f5(o outer5) int              { return o.inner.read() }
func FGenericMissingDepOrder() int { return first5 }

// A method declared on the instantiated generic type itself is a
// dependency of the selector.
type box6[T any] struct{}

func (box6[T]) read() int { return later6 }

var first6 = box6[int]{}.read()
var later6 = 42

func FGenericOwnMethodDep() string { return fmt.Sprint(first6, later6) }

// A type argument binding is scoped to its own type declaration. Here
// holder7.v is the package type t7, not box7's type argument other7.
type t7 struct{}

func (t7) read() int { return later7 }

type holder7 struct{ v t7 }
type other7 struct{ read int }
type box7[t7 any] struct{ holder7 }

var first7 = box7[other7]{}.v.read()
var later7 = 42

func FGenericEnvScope() string { return fmt.Sprint(first7, later7) }

// Writes through a preinitialized cell survive a declaration that has no
// initializer, while an explicit zero initializer overwrites them.
type iface8 interface{ read() int }
type impl8 struct{}
type impl8b struct{}

func (impl8) read() int {
	p := &later8
	*p = 7
	return later8
}
func (impl8b) read() int {
	p := &later8b
	*p = 7
	return later8b
}
func f8(i iface8) int { return i.read() }

var first8 = f8(impl8{})
var later8 int

var first8b = f8(impl8b{})
var later8b int = 0

func FPreinitWriteNoInit() string       { return fmt.Sprint(first8, later8) }
func FPreinitWriteExplicitZero() string { return fmt.Sprint(first8b, later8b) }

// Aliasing the underlying named type must not make its declared methods
// visible again through a defined-type chain.
type inner9 struct{}

func (inner9) read() int { return later9 }

type base9 struct{ inner9 }

func (base9) read() int { return 99 }

type alias9 = base9
type wrap9 alias9

var first9 = wrap9{}.read()
var later9 = 42

func FAliasDefinedChainDep() string { return fmt.Sprint(first9, later9) }

// Substituting an embedded generic type must not reinterpret the resulting
// package type as another type parameter of the outer declaration.
type b10 struct{}

func (b10) read() int { return later10 }

type other10 struct{ read int }
type box10[T any] struct{ v T }
type outer10[A, b10 any] struct{ box10[A] }

var first10 = outer10[b10, other10]{}.v.read()
var later10 = 42

func FGenericNoDoubleSubst() string { return fmt.Sprint(first10, later10) }

// A promoted generic field keeps its declaration context while the member
// walk resolves the type parameter chain needed by the method selector.
var first11 = outer11[item11]{}.value.read()
var later11 = 42

func FGenericPromotedValueDep() string { return fmt.Sprint(first11, later11) }

// Interface dispatch hides the concrete method from the static init-order
// oracle. The first example takes only the variable's address before its
// initializer; storage identity must survive and the initializer must run once.
type iface12 interface{ read() *int }
type impl12 struct{}

func (impl12) read() *int  { return &later12 }
func get12(r iface12) *int { return r.read() }

var order12 = ""
var first12 = get12(impl12{})
var later12 = makeInt12()

func makeInt12() int {
	order12 += "init;"
	return 42
}
func FPreinitLazyCell() string {
	return fmt.Sprintf("%s|%v %d %d", order12, first12 == &later12, *first12, later12)
}

// The dynamically reached read observes the typed zero before later13's
// initializer; the initializer itself still runs exactly once, in order.
type iface13 interface{ read() int }
type impl13 struct{}

func (impl13) read() int {
	order13 += "read;"
	return later13 + 1
}
func get13(r iface13) int { return r.read() }

var order13 = ""
var first13 = get13(impl13{})
var later13 = makeInt13()

func makeInt13() int {
	order13 += "init;"
	return 42
}
func FPreinitLazyZero() string {
	return fmt.Sprintf("%s|%d %d", order13, first13, later13)
}

// The same zero is visible when the dynamic read goes through the published
// pointer instead of naming the global directly.
type impl14 struct{}

func (impl14) read() int {
	order14 += "read;"
	p := &later14
	return *p + 1
}
func get14(r iface13) int { return r.read() }

var order14 = ""
var first14 = get14(impl14{})
var later14 = makeInt14()

func makeInt14() int {
	order14 += "init;"
	return 42
}
func FPreinitLazyPointerZero() string {
	return fmt.Sprintf("%s|%d %d", order14, first14, later14)
}

// A type-consuming operation on the published address resolves the type
// without running later15's initializer early.
type iface15 interface{ read() string }
type impl15 struct{}

func (impl15) read() string {
	order15 += "read;"
	return fmt.Sprintf("%T", &later15)
}
func get15(r iface15) string { return r.read() }

var order15 = ""
var first15 = get15(impl15{})
var later15 = makeInt15()

func makeInt15() int {
	order15 += "init;"
	return 42
}
func FPreinitLazyTypeOp() string {
	return fmt.Sprintf("%s|%s %d", order15, first15, later15)
}

// Concurrent reads through the same early pointer wait for the lazy zero
// instead of observing its internal placeholder.
type iface16 interface{ read() int }
type impl16 struct{}

func (impl16) read() int {
	p := &later16
	start := make(chan struct{})
	done := make(chan int, 2)
	go func() { <-start; done <- (*p)[0] }()
	go func() { <-start; done <- (*p)[0] }()
	close(start)
	return <-done + <-done
}
func get16(r iface16) int { return r.read() }

var first16 = get16(impl16{})
var later16 = [1000000]int{3}

func FPreinitLazyConcurrentRead() string {
	return fmt.Sprintf("%d %d", first16, later16[0])
}

// Lazy preparation triggered by a child goroutine must not inspect the
// parent VM's live call stack while that parent keeps calling functions.
type iface17 interface{ read() int }
type impl17 struct{}

func tick17(x int) int { return x + 1 }

func (impl17) read() int {
	p := &later17
	start := make(chan struct{})
	done := make(chan int, 1)
	go func() { <-start; done <- (*p)[0] }()
	close(start)
	n := 0
	for i := 0; i < 10000; i++ {
		n = tick17(n)
	}
	return <-done + n
}
func get17(r iface17) int { return r.read() }

var first17 = get17(impl17{})
var later17 = [100000]int{3}

func FPreinitLazyConcurrentPrepareFrame() string {
	return fmt.Sprintf("%d %d", first17, later17[0])
}

// Following type-parameter bindings is substitution bookkeeping and must
// not consume the member-promotion depth budget before reaching item18.Read.
type decoy18 struct{}

func (decoy18) Read() int { return -1 }

type item18 struct{}

func (item18) Read() int { return later18 }

type chain1[T any] struct{ a chain2[T] }
type chain2[T any] struct{ a chain3[T] }
type chain3[T any] struct{ a chain4[T] }
type chain4[T any] struct{ a chain5[T] }
type chain5[T any] struct{ a chain6[T] }
type chain6[T any] struct{ a chain7[T] }
type chain7[T any] struct{ a chain8[T] }
type chain8[T any] struct{ v T }

var first18 = chain1[item18]{}.a.a.a.a.a.a.a.v.Read()
var later18 = 42

func FGenericBindingDepthDep() string { return fmt.Sprint(first18, later18) }

// A generic defined type does not inherit base19's own read, only the one
// promoted from inner19. Selecting through base19 itself still finds its own.
type inner19 struct{}

func (inner19) read() int { return later19 }

type base19[T any] struct{ inner19 }

func (base19[T]) read() int { return 99 }

type wrap19[T any] base19[T]

var first19 = wrap19[int]{}.read()
var later19 = 42

func FGenericDefinedChainDep() string {
	return fmt.Sprint(first19, later19, base19[int]{}.read())
}

// A generic alias in the chain does not make base20's own read visible again.
type inner20 struct{}

func (inner20) read() int { return later20 }

type base20[T any] struct{ inner20 }

func (base20[T]) read() int { return 99 }

type alias20[T any] = base20[T]
type wrap20[T any] alias20[T]

var first20 = wrap20[int]{}.read()
var later20 = 42

func FGenericAliasDefinedChainDep() string { return fmt.Sprint(first20, later20) }

// Selecting through a generic alias directly does reach the target's own method.
type base21[T any] struct{}

func (base21[T]) read() int { return later21 }

type alias21[T any] = base21[T]

var first21 = alias21[int]{}.read()
var later21 = 42

func FGenericAliasOwnMethodDep() string { return fmt.Sprint(first21, later21) }
