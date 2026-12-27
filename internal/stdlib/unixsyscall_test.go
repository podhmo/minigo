package stdlib

import (
	"strings"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func TestUnixSyscallRefuses(t *testing.T) {
	pkg := &runtime.Package{Path: "golang.org/x/sys/unix"}
	for _, name := range []string{"Syscall", "Syscall6", "RawSyscall", "SyscallNoError"} {
		impl, ok := AsmImpl(pkg, name, true)
		if !ok {
			t.Fatalf("%s: no implementation, so it would return zeros", name)
		}
		args := []runtime.Value{int64(87), int64(0), int64(0), int64(0)}
		_, err := impl.(*runtime.BuiltinFunc).Fn(nil, args)
		if err == nil || !strings.Contains(err.Error(), "scripts cannot make system calls") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, ok := AsmImpl(pkg, "Unlink", false); ok {
		t.Error("a function with a body was replaced")
	}
}
