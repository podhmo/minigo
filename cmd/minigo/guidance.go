package main

import "strings"

// errorGuidance returns a short next-action hint for failures whose useful
// response depends on minigo's host/source boundary. It intentionally points
// to local help and repository documentation instead of inventing an error
// taxonomy.
func errorGuidance(msg string) string {
	switch {
	case strings.Contains(msg, "directory refs do not retarget the module context"):
		return "next step: run minigo from inside the module that owns the directory ref; see 'minigo help discovery'.\n"
	case strings.Contains(msg, "cgo is not supported"):
		return "next step: cgo cannot be interpreted; use a host binding or avoid that execution path. See 'minigo help discovery'.\n"
	case strings.Contains(msg, "runtime trap:"):
		return "next step: a runtime trap means execution reached an unsupported or unresolved path; it is not a whole-program compile failure. If a missing host member is involved, consider Bind/gen-intrinsics or --src; if source hits unsafe/cgo/runtime internals, prefer a host binding. See 'minigo help discovery' and docs/ja/minigo-architecture.md.\n"
	case strings.Contains(msg, "undefined:"):
		return "next step: first check whether the script name is misspelled. If the name should come from a host-bound package, inspect the binding, generate members with gen-intrinsics, or retry that package with --src. See 'minigo help discovery'.\n"
	default:
		return ""
	}
}
