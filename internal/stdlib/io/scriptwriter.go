package io

import (
	"fmt"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// scriptWriter adapts a script-side Write method to io.Writer so
// fmt.Fprint* writes through a writer implemented in the script.
type scriptWriter struct {
	v    runtime.MemberCaller
	orig runtime.Value
}

// scriptWriterStringer adds the io.StringWriter surface when the script
// type statically satisfies its exact signature. Keeping it as a variant
// prevents a Write-only script value from answering a host StringWriter
// type assertion it would fail in Go.
type scriptWriterStringer struct{ *scriptWriter }

func (w *scriptWriter) ScriptValue() runtime.Value { return w.orig }

func (s *scriptWriterStringer) WriteString(str string) (int, error) {
	m, ok := runtime.StrictIfaceMember(s.v, s.orig, "WriteString")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	r, err := s.v.Call(m, []runtime.Value{str})
	if err != nil {
		panic(err)
	}
	n, err2 := readResult(s.v, r)
	return n, err2
}

func (s *scriptWriter) Write(p []byte) (int, error) {
	m, ok := runtime.StrictIfaceMember(s.v, s.orig, "Write")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	r, err := s.v.Call(m, []runtime.Value{stdlib.ScriptVal(p)})
	if err != nil {
		panic(err)
	}
	switch t := r.(type) {
	case *runtime.Tuple:
		var n int
		if len(t.Elems) > 0 {
			if i, ok := runtime.Unwrap(t.Elems[0]).(int64); ok {
				n = int(i)
			}
		}
		if len(t.Elems) > 1 {
			return n, hostbridge.HostErrOf(s.v, t.Elems[1])
		}
		return n, nil
	default:
		if i, ok := runtime.Unwrap(r).(int64); ok {
			return int(i), nil
		}
		return 0, nil
	}
}
