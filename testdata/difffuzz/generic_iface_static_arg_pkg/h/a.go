package h

import "github.com/podhmo/minigo/testdata/difffuzz/generic_iface_static_arg_pkg/u"

var G = u.NewF()
var H = G
var M = map[string]u.F{"a": G}
var N = M["a"]
