// Package io moves the io installer and the script-reader/writer
// adapters out of the root package (P2-12). The adapters need two
// engine hooks supplied by the caller: MethodSetOf (env's
// MethodSetOfValue) and UnwrapArg (the fmt argument box unwrap).
package io

import (
	"bytes"
	"fmt"
	"go/constant"
	"io"
	"os"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// Adapters carries the engine hooks the reader/writer adapters need:
// MethodSetOf reports a value's declared method set (env.MethodSetOfValue)
// and UnwrapArg peels the fmt argument box off a `&x` reference.
type Adapters struct {
	MethodSetOf func(any) map[string]bool
	UnwrapArg   func(any) any
	// Live is the caller to use for a script value that a host stream kept
	// with vc: another one than vc when the process of vc has ended.
	Live func(vc runtime.MemberCaller) runtime.MemberCaller
	// Enter makes vc what Live answers on this goroutine until leave.
	Enter func(vc runtime.VMCaller) (leave func())

	readerFrom *runtime.TypeDef // io.ReaderFrom, set by Install
}

func (ad *Adapters) live(vc runtime.MemberCaller) runtime.MemberCaller {
	if ad.Live == nil {
		return vc
	}
	return ad.Live(vc)
}

func leaveNothing() {}

// EnterFor is Enter for a bound function that is about to use stream, an
// adapted reader or writer. Only a host stream that wraps another one can
// hold a script value from an earlier call.
func (ad *Adapters) EnterFor(vc runtime.VMCaller, stream any) (leave func()) {
	switch stream.(type) {
	case nil, *scriptReader, *scriptReaderWriterTo, *scriptByteReader,
		*scriptWriter, *scriptWriterStringer, *scriptWriterReaderFrom, *scriptWriterStringerReaderFrom,
		*bytes.Buffer, *bytes.Reader, *strings.Builder, *strings.Reader, *os.File, runtime.TaskOutputWriter:
		return leaveNothing
	}
	if ad.Enter == nil {
		return leaveNothing
	}
	return ad.Enter(vc)
}

// Install binds the io intrinsics: interface typedefs so script values
// can declare and satisfy them, the host sentinels (err == io.EOF must
// compare by pointer), and the Copy/Read*/Write* helpers — each adapted
// through Adapters so script-defined readers/writers resolve by method
// set.
func Install(bind stdlib.Bind, h stdlib.Helpers, ad *Adapters) {
	// io: bound as natives because the interpreted io package cannot provide
	// singleton identity — `err == io.EOF` compares GoValues by pointer, so
	// EOF must be the real host sentinel. Reader/Writer interfaces are
	// typedefs so script values can declare and satisfy them.
	// ioCall adapts host io helpers: 'r'/'w' adapt a reader/writer through
	// the caller's VM, uppercase 'W' leaves an escaping writer unbound, and
	// 'v' is verbatim. A trailing '*' repeats the first spec letter.
	ioCall := func(name, spec string, f func(a []any) (any, error)) *runtime.BuiltinFunc {
		return &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			n := len(spec)
			if n > 0 && spec[n-1] == '*' {
				// variadic: io.MultiReader() with zero args is valid
			} else if len(args) != n {
				return nil, fmt.Errorf("%s needs %d args, got %d", name, n, len(args))
			}
			a := make([]any, len(args))
			for i := range args {
				c := spec[0]
				if n > 0 && spec[n-1] != '*' {
					c = spec[i]
				}
				switch c {
				case 'r':
					r, err := ad.AsReaderVM(vc, args[i])
					if err != nil {
						return nil, err
					}
					a[i] = r
				case 'w', 'W':
					w, err := ad.AsWriterVM(vc, args[i])
					if err != nil {
						return nil, err
					}
					a[i] = w
					if c == 'w' {
						a[i] = runtime.WriterForTask(w, runtime.CallerTask(vc))
					}
				default:
					a[i] = args[i]
				}
			}
			for i := range a {
				c := spec[0]
				if spec[n-1] != '*' {
					c = spec[i]
				}
				if c != 'v' {
					defer ad.EnterFor(vc, a[i])()
				}
			}
			return f(a)
		}}
	}

	ad.readerFrom = stdlib.InterfaceType[io.ReaderFrom]("io.ReaderFrom")
	bind("io", map[string]runtime.Value{
		"Reader":          stdlib.InterfaceType[io.Reader]("io.Reader"),
		"Writer":          stdlib.InterfaceType[io.Writer]("io.Writer"),
		"Closer":          stdlib.InterfaceType[io.Closer]("io.Closer"),
		"ReadWriter":      stdlib.InterfaceType[io.ReadWriter]("io.ReadWriter"),
		"Seeker":          stdlib.InterfaceType[io.Seeker]("io.Seeker"),
		"ReadSeeker":      stdlib.InterfaceType[io.ReadSeeker]("io.ReadSeeker"),
		"WriterAt":        stdlib.InterfaceType[io.WriterAt]("io.WriterAt"),
		"ReaderAt":        stdlib.InterfaceType[io.ReaderAt]("io.ReaderAt"),
		"ReaderFrom":      ad.readerFrom,
		"WriterTo":        stdlib.InterfaceType[io.WriterTo]("io.WriterTo"),
		"ByteReader":      stdlib.InterfaceType[io.ByteReader]("io.ByteReader"),
		"ByteWriter":      stdlib.InterfaceType[io.ByteWriter]("io.ByteWriter"),
		"ByteScanner":     stdlib.InterfaceType[io.ByteScanner]("io.ByteScanner"),
		"RuneReader":      stdlib.InterfaceType[io.RuneReader]("io.RuneReader"),
		"RuneScanner":     stdlib.InterfaceType[io.RuneScanner]("io.RuneScanner"),
		"StringWriter":    stdlib.InterfaceType[io.StringWriter]("io.StringWriter"),
		"ReadCloser":      stdlib.InterfaceType[io.ReadCloser]("io.ReadCloser"),
		"WriteCloser":     stdlib.InterfaceType[io.WriteCloser]("io.WriteCloser"),
		"ReadWriteCloser": stdlib.InterfaceType[io.ReadWriteCloser]("io.ReadWriteCloser"),
		"WriteSeeker":     stdlib.InterfaceType[io.WriteSeeker]("io.WriteSeeker"),
		"ReadSeekCloser":  stdlib.InterfaceType[io.ReadSeekCloser]("io.ReadSeekCloser"),
		"ReadWriteSeeker": stdlib.InterfaceType[io.ReadWriteSeeker]("io.ReadWriteSeeker"),
		"NewSectionReader": h.Fn3("io.NewSectionReader", func(a []any) (any, error) {
			ra, ok := a[0].(io.ReaderAt)
			if !ok {
				if g, isGV := a[0].(*runtime.GoValue); isGV {
					if rr, isRA := g.V.(io.ReaderAt); isRA {
						ra = rr
						ok = true
					}
				}
			}
			if !ok {
				return nil, fmt.Errorf("io.NewSectionReader: not an io.ReaderAt: %T", a[0])
			}
			return &runtime.GoValue{V: io.NewSectionReader(ra, stdlib.Int64Of(a[1]), stdlib.Int64Of(a[2]))}, nil
		}, io.NewSectionReader),
		"EOF":              stdlib.ErrVal(io.EOF),
		"ErrClosedPipe":    stdlib.ErrVal(io.ErrClosedPipe),
		"ErrNoProgress":    stdlib.ErrVal(io.ErrNoProgress),
		"ErrShortBuffer":   stdlib.ErrVal(io.ErrShortBuffer),
		"ErrShortWrite":    stdlib.ErrVal(io.ErrShortWrite),
		"ErrUnexpectedEOF": stdlib.ErrVal(io.ErrUnexpectedEOF),
		"Discard":          &runtime.GoValue{V: io.Discard},
		// *io.LimitedReader assertions (http's body.readLocked probes
		// `lr.N == 0` for early-EOF) need the typedef; field reads like
		// `lr.N` dispatch on the host struct through reflection.
		"LimitedReader":   stdlib.HostType("io.LimitedReader", func() any { return &io.LimitedReader{} }),
		"PipeReader":      stdlib.HostType("io.PipeReader", func() any { return &io.PipeReader{} }),
		"PipeWriter":      stdlib.HostType("io.PipeWriter", func() any { return &io.PipeWriter{} }),
		"OffsetWriter":    stdlib.HostType("io.OffsetWriter", func() any { return &io.OffsetWriter{} }),
		"NewOffsetWriter": &runtime.GoValue{V: io.NewOffsetWriter},
		"SectionReader":   stdlib.HostType("io.SectionReader", func() any { return &io.SectionReader{} }),
		"SeekStart":       &runtime.UConst{V: constant.MakeInt64(io.SeekStart)},
		"SeekCurrent":     &runtime.UConst{V: constant.MakeInt64(io.SeekCurrent)},
		"SeekEnd":         &runtime.UConst{V: constant.MakeInt64(io.SeekEnd)},
		"ReadAll": ioCall("io.ReadAll", "r", func(a []any) (any, error) {
			b, rerr := io.ReadAll(a[0].(io.Reader))
			return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(b), stdlib.ErrVal(rerr)}}, nil
		}),
		"WriteString": ioCall("io.WriteString", "wv", func(a []any) (any, error) {
			n, werr := io.WriteString(a[0].(io.Writer), stdlib.Str(a[1]))
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(werr)}}, nil
		}),
		"Copy": ioCall("io.Copy", "wr", func(a []any) (any, error) {
			n, cerr := io.Copy(a[0].(io.Writer), a[1].(io.Reader))
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(cerr)}}, nil
		}),
		"CopyBuffer": ioCall("io.CopyBuffer", "wrv", func(a []any) (any, error) {
			n, cerr := io.CopyBuffer(a[0].(io.Writer), a[1].(io.Reader), stdlib.ByteSlice(a[2]))
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(cerr)}}, nil
		}),
		"CopyN": ioCall("io.CopyN", "wrv", func(a []any) (any, error) {
			n, cerr := io.CopyN(a[0].(io.Writer), a[1].(io.Reader), stdlib.Int64Of(a[2]))
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(cerr)}}, nil
		}),
		// ReadFull borrows the script buffer instead of a byteSlice copy —
		// a copy would drop the reader's writes and leave the script slice
		// untouched (#362).
		"ReadFull": ioCall("io.ReadFull", "rv", func(a []any) (any, error) {
			bs, commit := stdlib.BorrowBytes(a[1])
			n, rerr := io.ReadFull(a[0].(io.Reader), bs)
			commit()
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(rerr)}}, nil
		}),
		"ReadAtLeast": ioCall("io.ReadAtLeast", "rvv", func(a []any) (any, error) {
			bs, commit := stdlib.BorrowBytes(a[1])
			n, rerr := io.ReadAtLeast(a[0].(io.Reader), bs, stdlib.IntOf(a[2]))
			commit()
			return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(rerr)}}, nil
		}),
		"LimitReader": ioCall("io.LimitReader", "rv", func(a []any) (any, error) {
			return &runtime.GoValue{V: io.LimitReader(a[0].(io.Reader), stdlib.Int64Of(a[1]))}, nil
		}),
		"TeeReader": ioCall("io.TeeReader", "rW", func(a []any) (any, error) {
			return &runtime.GoValue{V: io.TeeReader(a[0].(io.Reader), a[1].(io.Writer))}, nil
		}),
		"MultiReader": ioCall("io.MultiReader", "r*", func(a []any) (any, error) {
			rs := make([]io.Reader, len(a))
			for i, x := range a {
				rs[i] = x.(io.Reader)
			}
			return &runtime.GoValue{V: io.MultiReader(rs...)}, nil
		}),
		"MultiWriter": ioCall("io.MultiWriter", "W*", func(a []any) (any, error) {
			ws := make([]io.Writer, len(a))
			for i, x := range a {
				ws[i] = x.(io.Writer)
			}
			return &runtime.GoValue{V: io.MultiWriter(ws...)}, nil
		}),
		"NopCloser": &runtime.BuiltinFunc{Name: "io.NopCloser", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("io.NopCloser needs 1 arg, got %d", len(args))
			}
			r, err := ad.AsReaderVM(vc, args[0])
			if err != nil {
				return nil, err
			}
			return &runtime.GoValue{V: io.NopCloser(r)}, nil
		}},
		"Pipe": h.Fn("io.Pipe", func(a []any) (any, error) {
			pr, pw := io.Pipe()
			return &runtime.Tuple{Elems: []runtime.Value{&runtime.GoValue{V: pr}, &runtime.GoValue{V: pw}}}, nil
		}, io.Pipe),
	})
}

// AsWriterVM pulls an io.Writer out of a bound handle (os.Stdout, an
// *os.File). When the VM is available and the value carries a Write method,
// it adapts into an io.Writer that calls back into the script.
func (ad *Adapters) AsWriterVM(vc runtime.MemberCaller, v any) (io.Writer, error) {
	// args arrive fmtArg'd: a *runtime.Cell (a `&b` address-of) surfaces
	// as the fmt box — unwrap back through the reference to the box.
	v = ad.UnwrapArg(v)
	// the method-set check runs on the box (&w keeps its pointer
	// receivers); the Write callback itself resolves on the unwrapped
	// value like before.
	orig := v
	if dv, ok := runtime.Deref(orig); ok {
		v = dv
	}
	v = stdlib.HostBoxOf(orig, v)
	if g, ok := v.(*runtime.GoValue); ok {
		v = g.V
	}
	if w, ok := v.(io.Writer); ok {
		return w, nil
	}
	if vc != nil && v != nil && v != runtime.NIL {
		if runtime.HasIfaceMethod(vc, orig, "Write") {
			w := &scriptWriter{ad: ad, v: vc, orig: orig}
			ws, rf := hostbridge.HasWriteString(vc, orig), ad.hasReadFrom(vc, orig)
			switch {
			case ws && rf:
				return &scriptWriterStringerReaderFrom{scriptWriterStringer{w}, scriptReaderFrom{w}}, nil
			case ws:
				return &scriptWriterStringer{w}, nil
			case rf:
				return &scriptWriterReaderFrom{w, scriptReaderFrom{w}}, nil
			}
			return w, nil
		}
	}
	return nil, fmt.Errorf("not an io.Writer: %T", v)
}

// AsReaderVM pulls an io.Reader out of a bound handle. When the VM is
// available, a script value advertising a Read method adapts to io.Reader
// through a callback proxy, like asWriterVM does for writers. When the
// value also advertises WriteTo the proxy implements it too — Go's
// NopCloser picks its concrete type off that interface, so the probe
// keeps `io.nopCloserWriterTo` vs `io.nopCloser` faithful. Advertisement
// is checked on the method set, not member selection: a method promoted
// from an embedded interface (net/http's nopCloser type probes) has no
// selectable member yet still declares the interface.
func (ad *Adapters) AsReaderVM(vc runtime.MemberCaller, v any) (io.Reader, error) {
	v = ad.UnwrapArg(v)
	if v == nil || v == runtime.NIL {
		return nil, nil
	}
	// the method-set check runs on the box (&r keeps its pointer
	// receivers in the set, a bare value loses them — Go's rule for
	// io.Reader); the Read callback binds through the same box.
	orig := v
	if dv, ok := runtime.Deref(orig); ok {
		v = dv
	}
	v = stdlib.HostBoxOf(orig, v)
	if g, ok := v.(*runtime.GoValue); ok {
		v = g.V
	}
	if r, ok := v.(io.Reader); ok {
		return r, nil
	}
	if vc != nil && v != nil && v != runtime.NIL {
		set := ad.MethodSetOf(orig)
		if set["Read"] {
			if set["WriteTo"] {
				return &scriptReaderWriterTo{scriptReader{ad: ad, v: vc, recv: orig}}, nil
			}
			return &scriptReader{ad: ad, v: vc, recv: orig}, nil
		}
	}
	return nil, fmt.Errorf("not an io.Reader: %T", v)
}

// scriptReader adapts a script-side Read method to io.Reader so host
// calls read through a reader implemented in the script. The member is
// resolved at call time: promoted interface methods advertise in the
// method set without a selectable member (the embedded slot may be nil,
// which then errors like a Go nil-interface dispatch).
type scriptReader struct {
	ad   *Adapters
	v    runtime.MemberCaller
	recv runtime.Value
}

// AsByteSourceVM is AsReaderVM for a host function that reads one byte at
// a time when the reader is an [io.ByteReader], so that it consumes nothing
// past its input: the proxy has ReadByte when the script declares it.
func (ad *Adapters) AsByteSourceVM(vc runtime.MemberCaller, v any) (io.Reader, error) {
	r, err := ad.AsReaderVM(vc, v)
	if err != nil {
		return nil, err
	}
	var s *scriptReader
	switch x := r.(type) {
	case *scriptReader:
		s = x
	case *scriptReaderWriterTo:
		s = &x.scriptReader
	default:
		return r, nil
	}
	if hostbridge.HasReadByte(vc, s.recv) {
		return &scriptByteReader{scriptReader: *s}, nil
	}
	return s, nil
}

// scriptByteReader adds a ReadByte proxy to scriptReader.
type scriptByteReader struct {
	scriptReader
}

func (s *scriptByteReader) ReadByte() (byte, error) {
	vc := s.ad.live(s.v)
	m, ok := runtime.StrictIfaceMember(vc, s.recv, "ReadByte")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	r, err := vc.Call(m, nil)
	if err != nil {
		panic(err) // like Read
	}
	c, err := readResult64(vc, r)
	return byte(c), err
}

// copyBackBytes mirrors a callee's writes to the script slice back into
// the host caller's buffer — a []byte param crossed to the script as a
// fresh element copy (see scriptVal), so writes the inner callReflectFunc
// already copied into the slice's elements would otherwise be lost (a
// reader that fills nothing visible makes every ReadLine loop forever).
func copyBackBytes(dst []byte, src runtime.Value, n int) {
	sl, ok := src.(*runtime.Slice)
	if !ok {
		return
	}
	for i := 0; i < n && int64(i) < sl.Len() && i < len(dst); i++ {
		dst[i] = byte(stdlib.Int64Of(sl.Elem(int64(i))))
	}
}

// scriptReaderWriterTo adds a WriteTo proxy: the pair of interfaces is
// what net/http's nopCloser type probes dispatch on.
type scriptReaderWriterTo struct {
	scriptReader
}

// ScriptValue hands back the script value the proxy adapts — a host
// field read returning the proxy (io.LimitedReader.R) resolves to the
// script's own concrete value, so `l.R.(*rd)` asserts like gc.
func (s *scriptReader) ScriptValue() runtime.Value { return s.recv }

// readResult decodes a script (n int, err error) pair.
func readResult(c runtime.MemberCaller, r runtime.Value) (int, error) {
	n, err := readResult64(c, r)
	return int(n), err
}

func readResult64(c runtime.MemberCaller, r runtime.Value) (int64, error) {
	if t, ok := r.(*runtime.Tuple); ok {
		var n int64
		if len(t.Elems) > 0 {
			if i, ok := runtime.Unwrap(t.Elems[0]).(int64); ok {
				n = i
			}
		}
		var werr error
		if len(t.Elems) > 1 {
			werr = hostbridge.HostErrOf(c, t.Elems[1])
		}
		return n, werr
	}
	if i, ok := runtime.Unwrap(r).(int64); ok {
		return i, nil
	}
	return 0, nil
}

func (s *scriptReader) Read(p []byte) (int, error) {
	vc := s.ad.live(s.v)
	m, ok := runtime.StrictIfaceMember(vc, s.recv, "Read")
	if !ok || m == nil || m == runtime.NIL {
		return 0, fmt.Errorf("runtime error: invalid memory address or nil pointer dereference")
	}
	pv := stdlib.ScriptVal(p)
	r, err := vc.Call(m, []runtime.Value{pv})
	if err != nil {
		// a panic inside the script Read propagates as a panic like
		// callOrPanic — io.Copy's caller must not see "panic: boom"
		// as an error return.
		panic(err)
	}
	n, err2 := readResult(vc, r)
	copyBackBytes(p, pv, n)
	return n, err2
}

func (s *scriptReaderWriterTo) WriteTo(w io.Writer) (int64, error) {
	return callCopier(s.ad.live(s.v), s.recv, "WriteTo", w)
}
