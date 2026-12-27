//go:build !linux

package stdlib

import "github.com/podhmo/minigo/internal/runtime"

func ioctlGetTermios(runtime.VMCaller, []runtime.Value) (runtime.Value, bool) { return nil, false }
