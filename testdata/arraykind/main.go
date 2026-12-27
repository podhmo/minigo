package main

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
)

type pair [2]string
type pairB pair
type pairAlias = pair
type namedSlice []string
type nested [2][2]int
type emptyStruct struct{}

type box[T any] struct {
	A [2]T
	S []T
}

func panicString(f func()) (s string) {
	defer func() {
		if r := recover(); r != nil {
			s = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

func localTypes() bool {
	type localArray [2]int
	type localSlice []int
	type localChain localArray
	var a localArray = localArray{1, 2}
	var c localChain = localChain(a)
	s := localSlice{1, 2}
	_, arrayOK := any(a).(localArray)
	_, chainOK := any(c).(localChain)
	_, sliceOK := any(s).(localSlice)
	_, notArray := any(s).([2]int)
	return arrayOK && chainOK && sliceOK && !notArray
}

// Compat keeps the array/slice distinction observable across copies,
// slicing, aliases, generics, host arrays, conversion, reflection and
// panics. It returns booleans rather than implementation-dependent panic
// text wherever possible.
func Compat() string {
	out := ""

	a := pair{"x", "y"}
	b := a
	b[0] = "changed"
	out += fmt.Sprintf("copy:%t;", a[0] == "x" && b[0] == "changed")

	as := a[:]
	as[1] = "z"
	_, sliceAssert := any(as).([]string)
	_, arrayAssert := any(as).(pair)
	out += fmt.Sprintf("slice:%t/%t/%t;", a[1] == "z", sliceAssert, !arrayAssert)

	ns := namedSlice{"n", "m"}
	ns2 := ns[:1]
	_, namedSliceOK := any(ns2).(namedSlice)
	_, anonSliceOK := any(ns2).([]string)
	out += fmt.Sprintf("namedslice:%t/%t;", namedSliceOK, !anonSliceOK)

	aa := any([2]int{1, 2})
	_, isArray := aa.([2]int)
	_, isSlice := aa.([]int)
	_, isB := aa.(pairB)
	_, arrayIsMap := aa.(map[int]int)
	_, sliceIsMap := any([]int{}).(map[int]int)
	out += fmt.Sprintf("assert:%t/%t/%t/%t/%t;", isArray, !isSlice, !isB, !arrayIsMap, !sliceIsMap)

	pb := pairB(a)
	palias := pairAlias(a)
	_, aliasOK := any(palias).(pair)
	out += fmt.Sprintf("chain:%t/%t/%t;", pb == pairB(a), palias == a, aliasOK)

	var z [0]emptyStruct
	zz := [0]emptyStruct{}
	var nz nested
	nz[1][1] = 3
	ncopy := nz
	ncopy[1][1] = 4
	out += fmt.Sprintf("shape:%t/%t/%t;", len(z) == 0, z == zz, nz[1][1] == 3 && ncopy[1][1] == 4)

	g := box[int]{A: [2]int{1, 2}, S: []int{3, 4}}
	gcopy := g
	gcopy.A[0] = 9
	gcopy.S[0] = 9
	out += fmt.Sprintf("generic:%t/%t;", g.A[0] == 1 && gcopy.A[0] == 9, g.S[0] == 9)

	sum := sha256.Sum256([]byte("x"))
	var sumAssign [32]byte = sum
	assignSame := sum == sumAssign
	sumCopy := sum
	sumCopy[0] ^= 255
	_, hostAssert := any(sum).([32]byte)
	hostSlice := sum[:]
	hostSlice[1] ^= 255
	out += fmt.Sprintf("host:%t/%t/%t/%t;", assignSame, sum[0] != sumCopy[0], hostAssert, sum[1] != sumAssign[1])

	pa := &pair{"p", "q"}
	ps := pa[:]
	ps[0] = "r"
	out += fmt.Sprintf("ptr:%t;", pa[0] == "r")

	conv := ([2]int)([]int{1, 2})
	convCopy := conv
	convCopy[0] = 9
	out += fmt.Sprintf("convert:%t;", conv == [2]int{1, 2} && convCopy == [2]int{9, 2})

	rt := reflect.TypeOf(a)
	arrayType := reflect.ArrayOf(2, reflect.TypeOf(""))
	made := reflect.Zero(arrayType).Interface()
	_, madeOK := made.([2]string)
	out += fmt.Sprintf("reflect:%t/%t/%t/%t;", rt.Kind() == reflect.Array, rt.Len() == 2, arrayType.Len() == 2, madeOK)

	boundsPanic := panicString(func() {
		arr := [1]int{}
		i := 2
		_ = arr[i]
	})
	uncomparablePanic := panicString(func() {
		x := any([1][]int{})
		y := any([1][]int{})
		_ = x == y
	})
	out += fmt.Sprintf("panic:%t/%t;", strings.Contains(boundsPanic, "index out of range [2] with length 1"), strings.Contains(uncomparablePanic, "uncomparable"))

	out += fmt.Sprintf("local:%t", localTypes())
	return out
}
