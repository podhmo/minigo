package main

import (
	"fmt"
	"math"
	"sync/atomic"
	"unsafe"
)

type F float64

func ptr[T any](s []byte, i int) *T {
	return (*T)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(s)), i*int(unsafe.Sizeof(*new(T)))))
}

type arr []byte

func (a *arr) at(i int) *float32 { return ptr[float32](*a, i) }

func bump(p *uint32) { *p += 3; *p++ }

func main() {
	b := make([]byte, 16)
	p := ptr[uint32](b, 1)
	*p = 0xCAFEBABE
	fmt.Println(b, *p)
	fmt.Printf("%T %T %v\n", p, *p, *p)
	bump(p)
	fmt.Printf("%x %v\n", *p, b)
	b[4] = 0
	fmt.Printf("%x\n", *p)
	i := ptr[int16](b, 3)
	fmt.Println(*i, *i < 0)
	x := *i + 1
	fmt.Println(x, p == ptr[uint32](b, 1), p == ptr[uint32](b, 0))
	*ptr[int8](b, 0) = -5
	fmt.Println(b[0], *ptr[int8](b, 0))
	f := ptr[float64](b, 1)
	*f = 1.5
	fmt.Println(b, *f, math.Float64bits(*f))
	*f *= 2
	fmt.Println(*f)
	g := ptr[F](b, 1)
	fmt.Printf("%T %v\n", *g, *g)
	a := arr(b)
	*a.at(0), *a.at(1) = 1, 2
	pi, pj := a.at(0), a.at(1)
	*pi, *pj = *pj, *pi
	fmt.Println(*a.at(0), *a.at(1), b[:8])
	fmt.Println(*a.at(0) < *a.at(1))
	q := (*byte)(unsafe.Pointer(p))
	fmt.Println(*q, b[4], q == &b[4])
	r := (*uint16)(unsafe.Add(unsafe.Pointer(p), 2))
	fmt.Println(*r)
	fmt.Println(uintptr(unsafe.Pointer(p)) == uintptr(unsafe.Pointer(&b[4])))
	atomic.StoreUint32(p, 7)
	fmt.Println(atomic.AddUint32(p, 1), b[4])
	fmt.Println(atomic.CompareAndSwapUint32(p, 8, 9), *p, atomic.LoadUint32(p))
	var c [8]byte
	w := (*uint64)(unsafe.Pointer(&c))
	*w = 258
	fmt.Println(c)
	var any1 any = *p
	_, ok := any1.(uint32)
	fmt.Println(ok)
	z := *p
	z -= 10
	fmt.Println(z)
}
