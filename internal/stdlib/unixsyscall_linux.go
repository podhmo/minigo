package stdlib

import (
	"syscall"
	"unsafe"

	"github.com/podhmo/minigo/internal/runtime"
)

// ioctlGetTermios runs Syscall(SYS_IOCTL, fd, TCGETS, &termios), filling in
// the unix.Termios of the script. ok is false for any other call.
func ioctlGetTermios(vc runtime.VMCaller, args []runtime.Value) (result runtime.Value, ok bool) {
	if uint64(Int64Of(args[0])) != syscall.SYS_IOCTL || uint64(Int64Of(args[2])) != syscall.TCGETS {
		return nil, false
	}
	table, ok := vc.(interface {
		PointerAt(uint64) (runtime.Value, bool)
	})
	if !ok {
		return nil, false
	}
	ref, ok := table.PointerAt(uint64(Int64Of(args[3])))
	if !ok {
		return nil, false
	}
	st := runtime.StructOf(ref)
	if st == nil || len(st.Fields) != 8 {
		return nil, false
	}
	cc, isArray := runtime.Unwrap(st.Fields[5]).(*runtime.Slice)
	if !isArray {
		return nil, false
	}
	var t syscall.Termios // at least as large as what the kernel writes
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(Int64Of(args[1])), syscall.TCGETS, uintptr(unsafe.Pointer(&t)))
	if errno == 0 {
		// the kernel leaves the two speeds, the last fields, alone
		for i, n := range []uint32{t.Iflag, t.Oflag, t.Cflag, t.Lflag, uint32(t.Line)} {
			st.Fields[i] = retagLike(st.Fields[i], int64(n))
		}
		for i := range min(int(cc.Len()), len(t.Cc)) {
			cc.SetElem(int64(i), int64(t.Cc[i]))
		}
	}
	return &runtime.Tuple{Elems: []runtime.Value{int64(0), int64(0), &runtime.GoValue{V: errno}}}, true
}

// retagLike returns n with the type tag old has.
func retagLike(old runtime.Value, n int64) runtime.Value {
	if tag, ok := old.(*runtime.Named); ok {
		return runtime.Tag(tag.Typ, n)
	}
	return n
}
