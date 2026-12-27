// Words stored into byte slices and struct fields through unsafe.Pointer.
package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const wordSize = int(unsafe.Sizeof(uintptr(0)))

type S struct {
	N uint32
	B [8]byte
}

func main() {
	b := []byte("hello, world! 0123456789")
	key := [4]byte{1, 2, 3, 200}
	var k [wordSize]byte
	for i := range k {
		k[i] = key[i&3]
	}
	kw := *(*uintptr)(unsafe.Pointer(&k))
	fmt.Printf("%x\n", kw)
	n := (len(b) / wordSize) * wordSize
	for i := 0; i < n; i += wordSize {
		*(*uintptr)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + uintptr(i))) ^= kw
	}
	fmt.Printf("%q\n", b)
	fmt.Println(*(*uint32)(unsafe.Pointer(&b[3])), *(*int16)(unsafe.Pointer(&b[3])), *(*uint64)(unsafe.Pointer(&b[8])))
	*(*uint32)(unsafe.Pointer(&b[1])) = 0x41424344
	*(*uint16)(unsafe.Pointer(&b[5])) += 0x101
	fmt.Printf("%q\n", b)
	s := S{N: 7}
	*(*uint64)(unsafe.Pointer(&s.B)) = 1<<63 + 5
	*(*float32)(unsafe.Pointer(&s.B[2])) = 1.5
	fmt.Println(s)
	*(*uint32)(unsafe.Pointer(&s.N)) *= 3
	*(*uint32)(unsafe.Pointer(&s)) |= 64
	fmt.Println(s.N)
	i := 0
	p := func() unsafe.Pointer { i++; return unsafe.Pointer(&s.N) }
	*(*uint32)(p()) += 1
	fmt.Println(i, s.N)
	x := 5
	*(*int)(unsafe.Pointer(&x)) = 9
	fmt.Println(x)
	fmt.Println(^os.FileMode(0777), ^os.ModeDir)
	fmt.Println(syscall.O_RDWR == os.O_RDWR, os.O_WRONLY|syscall.O_RDWR)
	func() {
		defer func() { fmt.Println(recover()) }()
		*(*uint32)(unsafe.Pointer(nil)) = 1
	}()
}
