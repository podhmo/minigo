//go:build !linux

package syscall

import "syscall"

var moreErrnos map[string]syscall.Errno
