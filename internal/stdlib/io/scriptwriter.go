package io

import (
	"fmt"
	"io"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// scriptWriter adapts a script-side Write method to io.Writer so
// fmt.Fprint* writes through a writer implemented in the script.
type scriptWriter struct {
	ad   *Adapters
	v    runtime.MemberCaller
	orig runtime.Value
}

// scriptWriterStringer adds the io.StringWriter surface when the script
// type statically satisfies its exact signature. Keeping it as a variant
// prevents a Write-only script value from answering a host StringWriter
// type assertion it would fail in Go.
type scriptWriterStringer struct{ *scriptWriter }

// scriptReaderFrom is the io.ReaderFrom surface of a script writer, which
// io.Copy prefers to Write.
type scriptReaderFrom struct{ w *scriptWriter }

type scriptWriterReaderFrom struct {
	*scriptWriter
	scriptReaderFrom
}

type scriptWriterStringerReaderFrom struct {
	scriptWriterStringer
	scriptReaderFrom
}

func (s scriptReaderFrom) ReadFrom(r io.Reader) (int64, error) {
	return callCopier(s.w.ad.live(s.w.v), s.w.orig, "ReadFrom", r)
}

// callCopier runs the script method name (ReadFrom or WriteTo) of recv on
// a stream; a stream that adapts a script value arrives as that value.
func callCopier(c runtime.MemberCaller, recv runtime.Value, name string, stream any) (int64, error) {
	m, ok := runtime.StrictIfaceMember(c, recv, name)
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	var arg runtime.Value = &runtime.GoValue{V: stream}
	if s, ok := stream.(interface{ ScriptValue() runtime.Value }); ok {
		arg = s.ScriptValue()
	}
	r, err := c.Call(m, []runtime.Value{arg})
	if err != nil {
		panic(err)
	}
	return readResult64(c, r)
}

// hasReadFrom reports whether v is an io.ReaderFrom. The name alone does
// not tell: net.PacketConn's ReadFrom is another method.
func (ad *Adapters) hasReadFrom(c runtime.MemberCaller, v runtime.Value) bool {
	if !runtime.HasIfaceMethod(c, v, "ReadFrom") {
		return false
	}
	full, ok := c.(runtime.VMCaller)
	if !ok || ad.readerFrom == nil {
		return true
	}
	_, err := full.Convert(ad.readerFrom, v)
	return err == nil
}

func (w *scriptWriter) ScriptValue() runtime.Value { return w.orig }

func (s *scriptWriterStringer) WriteString(str string) (int, error) {
	vc := s.ad.live(s.v)
	m, ok := runtime.StrictIfaceMember(vc, s.orig, "WriteString")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	r, err := vc.Call(m, []runtime.Value{str})
	if err != nil {
		panic(err)
	}
	n, err2 := readResult(vc, r)
	return n, err2
}

func (s *scriptWriter) Write(p []byte) (int, error) {
	vc := s.ad.live(s.v)
	m, ok := runtime.StrictIfaceMember(vc, s.orig, "Write")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	r, err := vc.Call(m, []runtime.Value{stdlib.ScriptVal(p)})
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
			return n, hostbridge.HostErrOf(vc, t.Elems[1])
		}
		return n, nil
	default:
		if i, ok := runtime.Unwrap(r).(int64); ok {
			return int(i), nil
		}
		return 0, nil
	}
}
