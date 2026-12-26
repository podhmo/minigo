// Package inputlog reports what a running script reads from the machine, so
// that a caller can later tell whether another run would read the same. The
// host bindings call it before they act. It is what internal/testlog is to
// the go command, and like that package it holds one logger per process.
package inputlog

import (
	"net"
	"path"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
)

// Logger receives the inputs. Its methods are called from any goroutine and
// before the operation, so what they see is the state the script starts from.
type Logger interface {
	// Path is an access to the file or directory at a host path, whether it
	// exists or not.
	Path(path string)
	// Tree is access to everything below a host directory.
	Tree(dir string)
	// Embed is a //go:embed of patterns in a package directory.
	Embed(dir string, patterns []string)
	// Env is an access to one environment variable, Environ to all of them.
	Env(name string)
	Environ()
	// Unknown is an operation whose inputs cannot be listed.
	Unknown(what string)
}

var current atomic.Pointer[Logger]

// Set installs l, or removes the logger when l is nil.
func Set(l Logger) {
	if l == nil {
		current.Store(nil)
		return
	}
	current.Store(&l)
}

func with(f func(Logger)) {
	if l := current.Load(); l != nil {
		f(*l)
	}
}

func Path(path string)                    { with(func(l Logger) { l.Path(path) }) }
func Tree(dir string)                     { with(func(l Logger) { l.Tree(dir) }) }
func Embed(dir string, patterns []string) { with(func(l Logger) { l.Embed(dir, patterns) }) }
func Env(name string)                     { with(func(l Logger) { l.Env(name) }) }
func Environ()                            { with(func(l Logger) { l.Environ() }) }
func Unknown(what string)                 { with(func(l Logger) { l.Unknown(what) }) }

// Dial logs a connection to addr as unknown unless it stays on this machine,
// where the other end is normally a server the script itself started.
func Dial(what, addr string) {
	if current.Load() == nil {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" || strings.HasPrefix(host, "/") || strings.HasPrefix(host, "@") {
		return
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return
	}
	Unknown(what)
}

// HostCall logs a call of a host function or method that no binding wraps.
// name is the bare name of a method; a function is known by its value.
func HostCall(name string, fn reflect.Value, args []reflect.Value) {
	if current.Load() == nil {
		return
	}
	if f := runtime.FuncForPC(fn.Pointer()); f != nil && !strings.HasPrefix(f.Name(), "reflect.") {
		name = f.Name()[strings.LastIndexByte(f.Name(), '.')+1:]
	}
	switch {
	case parsesFiles(name):
		Unknown(name)
	case strings.HasPrefix(name, "Dial"): // net.Dialer
		addr := ""
		for _, a := range args {
			if a.Kind() == reflect.String {
				addr = a.String() // the address follows the network
			}
		}
		Dial(name, addr)
	case strings.HasPrefix(name, "Lookup") && len(name) > len("Lookup"): // net.Resolver
		Unknown(name)
	}
}

func parsesFiles(name string) bool { // text/template, html/template
	return name == "ParseFiles" || name == "ParseGlob"
}

// pure are the packages whose functions read nothing from the machine, except
// for those that parsesFiles names. The standard library's encoding packages
// are pure too.
var pure = []string{
	"bytes", "cmp", "errors", "fmt", "html", "html/template", "maps", "math", "math/bits", "net/url", "path",
	"regexp", "slices", "sort", "strconv", "strings", "text/template", "time", "unicode", "unicode/utf16", "unicode/utf8",
}

// HostValue logs that the function at pc goes to host code that may call it
// without its binding. What it reads is then unknown, unless it is a function
// of a pure package or one that logs by itself.
func HostValue(pc uintptr) {
	if current.Load() == nil {
		return
	}
	full := ""
	if f := runtime.FuncForPC(pc); f != nil {
		full = f.Name()
	}
	dir, last := path.Split(full)
	pkg, name, _ := strings.Cut(last, ".")
	pkg = dir + pkg
	switch {
	case pkg == "github.com/podhmo/minigo/internal/stdlib": // Getenv and the like
	case (slices.Contains(pure, pkg) || strings.HasPrefix(pkg, "encoding/")) && !parsesFiles(name):
	default:
		Unknown(full)
	}
}
