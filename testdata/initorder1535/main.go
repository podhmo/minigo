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
