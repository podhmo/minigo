package main

import (
	"io"

	"example.com/hostio"
)

var writeStringRan bool

type writeStringInner struct{}

func (writeStringInner) WriteString(s string) (int, error) {
	writeStringRan = true
	return len(s), nil
}

type writeStringOuter struct{ *writeStringInner }

func (writeStringOuter) Write(p []byte) (int, error) { return len(p), nil }

// NilWriteStringProvider adapts a writer whose WriteString is promoted
// through a nil embedded pointer. The host's io.WriteString fast path
// must dispatch to it and panic before the method body.
func NilWriteStringProvider() (out string) {
	writeStringRan = false
	defer func() {
		if recover() != nil && !writeStringRan {
			out = "panic"
		}
	}()
	var w writeStringOuter
	hostio.WriteString(w)
	return "no panic"
}

type writeStringIface interface {
	WriteString(string) (int, error)
}

type writeStringIfaceOuter struct{ writeStringIface }

func (writeStringIfaceOuter) Write(p []byte) (int, error) { return len(p), nil }

// NilWriteStringIface adapts a writer whose WriteString is promised by
// a nil embedded interface. Dispatch must panic instead of falling back
// to Write.
func NilWriteStringIface() (out string) {
	defer func() {
		if recover() != nil {
			out = "panic"
		}
	}()
	var w writeStringIfaceOuter
	hostio.WriteString(w)
	return "no panic"
}

var writeRan bool

type writeInner struct{}

func (writeInner) Write(p []byte) (int, error) {
	writeRan = true
	return len(p), nil
}

type writeOuter struct{ *writeInner }

// NilWriteProvider adapts a writer whose Write itself is promoted
// through a nil embedded pointer. It still implements io.Writer
// statically; invoking Write must panic before the method body.
func NilWriteProvider() (out string) {
	writeRan = false
	defer func() {
		if recover() != nil && !writeRan {
			out = "panic"
		}
	}()
	var w writeOuter
	hostio.WriteString(w)
	return "no panic"
}

// StdlibNilWriteStringProvider is NilWriteStringProvider through the
// bound io.WriteString helper's own script-writer adapter.
func StdlibNilWriteStringProvider() (out string) {
	writeStringRan = false
	defer func() {
		if recover() != nil && !writeStringRan {
			out = "panic"
		}
	}()
	var w writeStringOuter
	_, _ = io.WriteString(w, "x")
	return "no panic"
}

// StdlibNilWriteStringIface is NilWriteStringIface through the bound
// io.WriteString helper's own script-writer adapter.
func StdlibNilWriteStringIface() (out string) {
	defer func() {
		if recover() != nil {
			out = "panic"
		}
	}()
	var w writeStringIfaceOuter
	_, _ = io.WriteString(w, "x")
	return "no panic"
}
