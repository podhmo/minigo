package bytes

import (
	"bytes"
	"fmt"
	"maps"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds bytes: the table is generated, and the functions that take
// a callback (Skip list in genbind) are written by hand below. FieldsFuncSeq
// stays unbound.
func Install(bind stdlib.Bind) {
	entries := bytesGenEntries()
	maps.Copy(entries, callbackEntries())
	bind("bytes", entries)
}

func callbackEntries() map[string]runtime.Value {
	return map[string]runtime.Value{
		"TrimFunc":      predFunc("bytes.TrimFunc", bytes.TrimFunc),
		"TrimLeftFunc":  predFunc("bytes.TrimLeftFunc", bytes.TrimLeftFunc),
		"TrimRightFunc": predFunc("bytes.TrimRightFunc", bytes.TrimRightFunc),
		"IndexFunc":     predFunc("bytes.IndexFunc", bytes.IndexFunc),
		"LastIndexFunc": predFunc("bytes.LastIndexFunc", bytes.LastIndexFunc),
		"ContainsFunc":  predFunc("bytes.ContainsFunc", bytes.ContainsFunc),
		"FieldsFunc":    predFunc("bytes.FieldsFunc", bytes.FieldsFunc),
		"Map": &runtime.BuiltinFunc{Name: "bytes.Map", Target: bytes.Map, SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("bytes.Map needs 2 args")
			}
			mapping := func(r rune) rune {
				res := hostbridge.CallOrPanic(v, args[0], []runtime.Value{int64(r)})
				// a negative result drops the rune
				return rune(stdlib.Int64Of(hostbridge.GoNative(res)))
			}
			return stdlib.ScriptVal(bytes.Map(mapping, stdlib.ByteSlice(hostbridge.GoNative(args[1])))), nil
		}},
	}
}

// predFunc binds a function that takes bytes and a rune predicate.
func predFunc[R any](name string, fn func([]byte, func(rune) bool) R) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, Target: fn, SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%s needs 2 args", name)
		}
		return stdlib.ScriptVal(fn(stdlib.ByteSlice(hostbridge.GoNative(args[0])), stdlib.RunePred(v, args[1]))), nil
	}}
}
