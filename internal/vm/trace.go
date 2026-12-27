// Package vm is the minigo stack-machine interpreter: it runs the
// [bytecode.Chunk] code produced by [github.com/podhmo/minigo/internal/compile].
//
// The host creates a [VM] with its [Hooks] filled in — the engine services
// the VM needs, such as builtins and lazy materialization of package
// members. [VM.Call] invokes a function-like value and is the error
// boundary: script panics and traps come back as errors. A *VM implements
// [runtime.VMCaller], through which host builtins call back into the script.
//
// Each Call runs inside a script process that the `go` statement's
// goroutines share. By default the outermost Call opens the process and
// ends it on return, stopping goroutines still running; to keep one
// process across several Calls, hold it with [VM.EnsureProc] instead.
//
// The process reports a deadlock when all its goroutines are parked with
// nothing left to wake them. Host intrinsics that will call into the
// script later, such as timers, must report the pending callback, or the
// waiting process may be reported as deadlocked.
package vm

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/podhmo/minigo/internal/runtime"
)

// trace appends a traceback entry (clickable position, package-qualified
// function, source line, and caret) to an unwinding Trap/Panic.
func (v *VM) trace(f *frame, r any) {
	pos := f.pos()
	exact := pos.IsValid()
	if !exact && f.fn.Decl != nil {
		// the frame failed before its first instruction (e.g. argument
		// coercion) — point at the function's declaration instead
		pos = f.fn.Decl.Pos()
	}
	entry := v.frameLine(f, pos, v.frameName(f), exact)
	addTraceFrame(r, entry, traceFrameInfo(f), v.tracebackMode)
}

// frameName renders f's function for a traceback entry — package-qualified
// like `main.Id[int]` for an instantiated generic and `main.(*T).M` for a
// pointer-receiver method.
func (v *VM) frameName(f *frame) string {
	name := f.fn.Name
	if f.fn.PtrRecv && f.fn.Recv != "" && strings.HasPrefix(name, f.fn.Recv+".") {
		name = "(*" + f.fn.Recv + ")" + name[len(f.fn.Recv):]
	}
	if len(f.fn.TParams) > 0 {
		args := make([]string, len(f.fn.TParams))
		for i, tp := range f.fn.TParams {
			args[i] = "?"
			if td, ok := f.fn.Binds[tp].(*runtime.TypeDef); ok {
				args[i] = td.Name
			}
		}
		name += "[" + strings.Join(args, ", ") + "]"
	}
	name = qualifyFuncName(f.fn.Pkg, name, f.fn.Recv)
	return name + "()"
}

// qualifyFuncName prefixes a package-local function symbol. Method names
// begin with their receiver type, not the package, so they must be qualified
// even when the receiver type and package share a name.
func qualifyFuncName(pkg *runtime.Package, name, recv string) string {
	if pkg == nil || pkg.Name == "" {
		return name
	}
	if recv != "" || !strings.HasPrefix(name, pkg.Name+".") {
		return pkg.Name + "." + name
	}
	return name
}

// frameLine formats one traceback entry as `at <path>:<line>:<column> in
// <name>` followed by the source text and a caret when the position is an
// exact instruction position. Paths are cwd-relative when possible so the
// contiguous path:line:col form is clickable in editors and terminals.
// Declaration-position fallbacks keep the line-only shape rather than
// pretending to be the current execution point.
func (v *VM) frameLine(f *frame, pos token.Pos, name string, exact bool) string {
	if !pos.IsValid() || f.fn.Pkg == nil || f.fn.Pkg.Fset == nil {
		return name
	}
	p := f.fn.Pkg.Fset.Position(pos)
	entry := fmt.Sprintf("at %s:%d", v.displayFilename(p.Filename), p.Line)
	if exact && p.Column > 0 {
		entry += fmt.Sprintf(":%d", p.Column)
	}
	entry += " in " + name
	if l := v.sourceLine(f.fn.Pkg, p.Filename, p.Line); l != "" {
		text, caret := sourceSnippet(l, p.Column, exact)
		if text != "" {
			entry += "\n\t\t" + text
			if caret > 0 {
				entry += "\n\t\t" + strings.Repeat(" ", caret-1) + "^"
			}
		}
	}
	return entry
}

// displayFilename renders filename relative to the invocation cwd when it
// is absolute. Paths inside that base get a ./ prefix; outside paths stay
// absolute. In-memory names such as repl.go stay untouched.
func (v *VM) displayFilename(filename string) string {
	abs := v.H.TracebackAbs
	if abs == nil {
		abs = v.H.CwdAbs
	}
	if filename == "" || !filepath.IsAbs(filename) || abs == nil {
		return filepath.ToSlash(filename)
	}
	rel, err := filepath.Rel(abs(""), filename)
	if err != nil {
		return filepath.ToSlash(filename)
	}
	if rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, `..\`) {
		return filepath.ToSlash(filename)
	}
	return filepath.ToSlash("./" + rel)
}

// CallerPCs implements [runtime.VMCaller]. Each PC stays resolvable for the
// life of v, so a caller that needs the sites only once uses CallSites.
func (v *VM) CallerPCs() []uintptr {
	sites := v.CallSites()
	base := len(v.pcSites)
	v.pcSites = append(v.pcSites, sites...)
	pcs := make([]uintptr, len(sites))
	for i := range pcs {
		pcs[i] = uintptr(base + i + 1)
	}
	return pcs
}

// CallSites implements [runtime.CallSiteLister]. Frames the in-flight panic
// already unwound appear where Go's traceback lists them: between the
// deferred-call chain and the still-live frames below.
func (v *VM) CallSites() []runtime.CallSite {
	sites := make([]runtime.CallSite, 0, len(v.frames)+len(v.unwinding))
	depth := len(v.frames)
	// unwinding stays populated through the drain even after the panic is
	// consumed, so the splice point is unwindDepth whenever it is non-empty.
	if len(v.unwinding) > 0 && v.unwindDepth < depth {
		depth = v.unwindDepth
	}
	for i := len(v.frames) - 1; i >= depth; i-- {
		sites = append(sites, v.callSite(v.frames[i]))
	}
	// unwound frames list grouped by their panic, newest unwind first:
	// a superseding panic's frames precede the superseded panic's
	// leftovers, matching Go's per-panic traceback order. Groups are
	// keyed by panic and ordered by their last pop.
	seen := map[*runtime.Panic]bool{}
	for i := len(v.unwinding) - 1; i >= 0; i-- {
		pn := v.unwinding[i].pn
		if seen[pn] {
			continue
		}
		seen[pn] = true
		// a deferred call's caller is the unwinder itself — Go's stack
		// lists `runtime.gopanic` between the deferred chain and the
		// panicking frames, so runtime.Caller(2) inside a deferred
		// call resolves to the panicking frame (issue5856).
		sites = append(sites, gopanicCallSite)
		for _, e := range v.unwinding {
			if e.pn == pn {
				sites = append(sites, v.callSite(e.f))
			}
		}
	}
	for i := depth - 1; i >= 0; i-- {
		sites = append(sites, v.callSite(v.frames[i]))
	}
	return sites
}

// CallerFrame implements [runtime.VMCaller].
func (v *VM) CallerFrame(pc uintptr) (runtime.CallSite, bool) {
	if pc == 0 || int(pc) > len(v.pcSites) {
		return runtime.CallSite{}, false
	}
	return v.pcSites[pc-1], true
}

// FuncSymbol returns the name Go's symbol table gives fn, such as
// main.(*T).M.
func FuncSymbol(fn *runtime.Function) string {
	name := fn.Name
	inst := ""
	if len(fn.TParams) > 0 || genericRecv(fn.Decl) {
		inst = "[...]" // gc leaves the type arguments out of a symbol
	}
	switch {
	case fn.Recv == "" || !strings.HasPrefix(name, fn.Recv+"."):
		name += inst
	case fn.PtrRecv:
		// gc spells a pointer-receiver method (*T).M in Frame.Function.
		name = "(*" + fn.Recv + inst + ")" + name[len(fn.Recv):]
	default:
		name = fn.Recv + inst + name[len(fn.Recv):]
	}
	// runtime.Frame.Function names the fully-qualified symbol —
	// `main.main`, `main.call.name` for methods (Name already carries
	// the receiver). Synthesized frames (`main.__init__`) are
	// pre-qualified.
	return qualifyFuncName(fn.Pkg, name, fn.Recv)
}

// genericRecv reports whether decl is a method of a generic type.
func genericRecv(decl *ast.FuncDecl) bool {
	if decl == nil || decl.Recv == nil || len(decl.Recv.List) == 0 {
		return false
	}
	typ := ast.Unparen(decl.Recv.List[0].Type)
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = ast.Unparen(star.X)
	}
	switch typ.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return true
	}
	return false
}

// callSite renders one frame for runtime.Callers: the function's Go
// symbol name and the source position it is (or was) executing.
func (v *VM) callSite(f *frame) runtime.CallSite {
	site := runtime.CallSite{Name: FuncSymbol(f.fn)}
	pos := f.pos()
	if !pos.IsValid() && f.fn.Decl != nil {
		pos = f.fn.Decl.Pos()
	}
	if pos.IsValid() && f.fn.Pkg != nil && f.fn.Pkg.Fset != nil {
		p := f.fn.Pkg.Fset.Position(pos)
		site.File = p.Filename
		if site.File == "" {
			// a `//line :N` directive records no filename — gc renders
			// the unrecorded file as "??" in Frame.File.
			site.File = "??"
		}
		site.Line = p.Line
	}
	return site
}

// initialTracebackMode captures the display setting when a process VM's
// first Call starts. After that the mode rides on the VM and on each error,
// so script os.Setenv/Unsetenv calls cannot change their own traceback.
func initialTracebackMode(h Hooks) runtime.TracebackMode {
	if h.TracebackMode != nil {
		if mode := h.TracebackMode(); mode != "" {
			return mode
		}
	}
	if os.Getenv("MINIGO_TRACEBACK") == "all" {
		return runtime.TracebackFull
	}
	return runtime.TracebackFolded
}

func stampTracebackMode(r any, mode runtime.TracebackMode) {
	switch e := r.(type) {
	case *runtime.Trap:
		if e.TracebackMode == "" {
			e.TracebackMode = mode
		}
	case *runtime.Panic:
		if e.TracebackMode == "" {
			e.TracebackMode = mode
		}
	}
}

// addTraceFrame appends one frame to a trap or panic while keeping its
// optional metadata aligned with the rendered frame list.
func addTraceFrame(r any, entry string, info runtime.TracebackFrame, mode runtime.TracebackMode) {
	stampTracebackMode(r, mode)
	switch e := r.(type) {
	case *runtime.Trap:
		e.AddTracebackFrame(entry, info)
	case *runtime.Panic:
		e.AddTracebackFrame(entry, info)
	}
}

// appendTraceFrames copies frames underneath r, preserving whatever
// metadata the original trace collected. Manually built traces may have a
// short or empty FrameInfo slice; missing entries mean "not stdlib".
func appendTraceFrames(r any, frames []string, infos []runtime.TracebackFrame, mode runtime.TracebackMode) {
	for i, entry := range frames {
		var info runtime.TracebackFrame
		if i < len(infos) {
			info = infos[i]
		}
		addTraceFrame(r, entry, info, mode)
	}
}

// traceFrameInfo classifies a script frame — or the call site a builtin
// error is attributed to — for traceback folding. A host builtin called
// directly from user code therefore stays visible, while interpreted
// stdlib internals fold.
func traceFrameInfo(f *frame) runtime.TracebackFrame {
	if f == nil || f.fn == nil || f.fn.Pkg == nil {
		return runtime.TracebackFrame{}
	}
	return runtime.TracebackFrame{
		PackagePath: f.fn.Pkg.Path,
		Standard:    f.fn.Pkg.Standard,
	}
}

// syntheticTraceFrame renders one synthetic entry as the one-element
// frame/metadata pair appendTraceFrames consumes.
func syntheticTraceFrame(v *VM, f *frame, pos token.Pos, name string) ([]string, []runtime.TracebackFrame) {
	return []string{v.frameLine(f, pos, name, true)}, []runtime.TracebackFrame{traceFrameInfo(f)}
}

// sourceSnippet renders one source line in the traceback's trimmed form and,
// when column is exact, the 1-based display cell of its caret. token columns
// count bytes; the caret counts approximate terminal display cells after tabs
// are expanded. Leading whitespace is removed by the
// traceback format, so the byte position is adjusted before it is mapped to
// display cells.
func sourceSnippet(line string, column int, exact bool) (text string, caret int) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", 0
	}
	text = expandTabs(trimmed)
	if !exact || column < 1 {
		return text, 0
	}
	leading := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
	rel := column - 1 - leading
	if rel < 0 {
		rel = 0
	}
	if rel > len(trimmed) {
		rel = len(trimmed)
	}
	return text, displayOffset(trimmed, rel) + 1
}

// displayOffset counts display cells in text before byte offset off. A tab
// is four cells because expandTabs renders it as four spaces; combining marks
// are zero and East Asian wide runes are two, approximating terminal width.
func displayOffset(text string, off int) int {
	cells := 0
	for i, r := range text {
		if i >= off {
			break
		}
		if r == '\t' {
			cells += 4
		} else {
			cells += runeDisplayCells(r)
		}
	}
	return cells
}

// runeDisplayCells approximates terminal width without taking a dependency
// on a wcwidth table. The wide ranges follow the common East Asian Width=W/F
// blocks; ambiguous-width runes stay one cell, matching most modern terminal
// defaults outside an East Asian locale.
func runeDisplayCells(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) ||
		r == 0x200b || (r >= 0xfe00 && r <= 0xfe0f) {
		return 0
	}
	for _, rg := range [][2]rune{
		{0x1100, 0x115f},   // Hangul Jamo
		{0x2e80, 0xa4cf},   // CJK radicals through Yi
		{0xac00, 0xd7a3},   // Hangul syllables
		{0xf900, 0xfaff},   // CJK compatibility ideographs
		{0xfe30, 0xfe4f},   // CJK compatibility forms
		{0xff00, 0xff60},   // fullwidth forms
		{0xffe0, 0xffe6},   // fullwidth signs
		{0x1f300, 0x1faff}, // emoji and symbols
		{0x20000, 0x2fffd}, // supplementary ideographs
		{0x30000, 0x3fffd}, // extension G and later planes
	} {
		if r >= rg[0] && r <= rg[1] {
			return 2
		}
	}
	return 1
}

// expandTabs renders tabs in a source snippet as four spaces so the caret's
// display-cell accounting matches the visible text.
func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	return strings.ReplaceAll(s, "\t", "    ")
}

// sourceLine returns the raw text of filename:line for traceback snippets.
// In-memory sources (REPL, generated files) come from syntax.File.Src;
// others are read from disk, but only when filename is a file the package
// actually loaded — never an arbitrary path — so an error message cannot
// leak text outside what the script already ran. Failures are silent — a
// traceback must never itself fail.
func (v *VM) sourceLine(pkg *runtime.Package, filename string, line int) string {
	if pkg == nil || pkg.FileByName == nil {
		return ""
	}
	sf := pkg.FileByName[filename]
	if sf == nil {
		return ""
	}
	if sf.Src != nil {
		return nthLine(sf.Src, line)
	}
	if v.srcCache == nil {
		v.srcCache = map[string][]string{}
	}
	lines, ok := v.srcCache[filename]
	if !ok {
		data, err := os.ReadFile(filename)
		if err != nil {
			v.srcCache[filename] = nil
			return ""
		}
		lines = strings.Split(string(data), "\n")
		v.srcCache[filename] = lines
	}
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// nthLine returns src's line-th line without its newline; "" when out of
// range.
func nthLine(src []byte, line int) string {
	if line < 1 {
		return ""
	}
	for i, l := range strings.Split(string(src), "\n") {
		if i == line-1 {
			return l
		}
	}
	return ""
}
