package main

import (
	"errors"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

func runExitCode(err error) int {
	var exitReq *runtime.ExitRequest
	var trap *runtime.Trap
	var panicErr *runtime.Panic
	switch {
	case errors.As(err, &exitReq):
		return exitReq.Code
	case errors.As(err, &trap):
		return 3
	case errors.As(err, &panicErr):
		return 2
	default:
		return 1
	}
}

func errorGuidance(msg string) string {
	switch {
	case strings.Contains(msg, "directory refs do not retarget the module context"):
		return "next step: run minigo from inside the module that owns the directory ref; see 'minigo help discovery'.\n"
	case strings.Contains(msg, "cgo is not supported"):
		return "next step: cgo cannot be interpreted; use a host binding or avoid that execution path. See 'minigo help discovery'.\n"
	case !strings.HasPrefix(msg, "panic:") && strings.Contains(msg, "minigo: import of \"") && strings.Contains(msg, "denied by package policy"):
		return "next step: this is a package-policy rejection, not an unsupported execution path. Review --deny or the host package policy before retrying. See 'minigo help discovery'.\n"
	case strings.HasSuffix(msg, "undefined: main.main") || strings.Contains(msg, "undefined: main.main ") || strings.Contains(msg, "undefined: main.main\n"):
		return "next step: the default entry function is main; pass the intended function name (for example 'minigo run ./script Main') or use --entry. See 'minigo help run' and 'minigo help discovery'.\n"
	case strings.Contains(msg, "undefined:"):
		return "next step: first check whether the script name is misspelled. When this appears as a runtime trap, execution reached the unresolved path rather than failing the whole program up front. If the name should come from a host-bound package, inspect the binding, generate members with gen-intrinsics, or retry that package with --src. See 'minigo help discovery'.\n"
	case strings.Contains(msg, "runtime trap:"):
		return "next step: a runtime trap means execution reached an unsupported or unresolved path; it is not a whole-program compile failure. If a missing host member is involved, consider Bind/gen-intrinsics or --src; if source hits unsafe/cgo/runtime internals, prefer a host binding. See 'minigo help discovery'.\n"
	default:
		return ""
	}
}
