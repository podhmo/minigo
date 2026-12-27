package stdlib

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
)

// unixSyscall implements the functions of golang.org/x/sys/unix that enter
// the kernel, Syscall and its variants. None of them does: a script reaches
// the operating system through the bound packages, whose access the host
// controls. The one request answered is reading the terminal attributes of
// a file descriptor, the way Go programs ask whether it is a terminal.
func unixSyscall(name string) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if name == "Syscall" && len(args) == 4 {
			if r, ok := ioctlGetTermios(vc, args); ok {
				return r, nil
			}
		}
		return nil, fmt.Errorf("unix.%s: scripts cannot make system calls", name)
	}
}
