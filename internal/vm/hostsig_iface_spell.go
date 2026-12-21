package vm

import (
	"sort"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// hostReflectIfaceSpelling spells an anonymous interface type argument
// the way reflect encodes it inside an instantiation name: the flattened
// method set in sorted order, `interface { M() int; N() string }`. It
// reports unspellable when a method carries no declared signature or is
// unexported — the declaring package qualification has no channel here.
func (v *VM) hostReflectIfaceSpelling(td *runtime.TypeDef) (string, bool) {
	if v.H.IfaceSigs == nil || v.H.IfaceReqs == nil {
		return "", false
	}
	sigs, err := v.H.IfaceSigs(td)
	if err != nil {
		return "", false
	}
	reqs, err := v.H.IfaceReqs(td)
	if err != nil {
		return "", false
	}
	if len(reqs) == 0 {
		return "interface {}", true
	}
	names := make([]string, 0, len(reqs))
	for key := range reqs {
		name := ifaceReqName(key)
		if name != key {
			return "", false
		}
		if sigs[key] == nil {
			return "", false
		}
		names = append(names, name)
	}
	sort.Strings(names)
	methods := make([]string, 0, len(names))
	for _, name := range names {
		fn := sigs[name]
		sig, pkg, file, binds := runtime.FuncSigOf(fn)
		if sig == nil {
			return "", false
		}
		from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
		s := runtime.TypReflectSpelling(sig, from)
		if !strings.HasPrefix(s, "func") || strings.Contains(s, "\x00") {
			return "", false
		}
		methods = append(methods, name+strings.TrimPrefix(s, "func"))
	}
	return "interface { " + strings.Join(methods, "; ") + " }", true
}
