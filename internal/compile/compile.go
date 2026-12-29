// Package compile lowers Go functions, package initializers and
// expressions to [bytecode.Chunk] values for the minigo stack VM.
//
// Every Go program compiles. A construct outside the supported subset
// compiles to a [bytecode.OpTrap] that fails at run time, with its
// position, only if execution reaches it.
//
// Only locals and upvalues are resolved at compile time. Any other name
// compiles to [bytecode.OpGlobal] or [bytecode.OpSetGlobal] and is looked
// up at run time (file imports, then package globals, then builtins),
// which keeps imports lazy.
package compile

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/spike"
	"github.com/podhmo/minigo/syntax"
)

// compiler holds the state for one chunk under construction.
type compiler struct {
	pkg  *runtime.Package // may be nil
	file *syntax.File
	fs   *fscope
	ch   *bytecode.Chunk
	ctrl []*ctrlCtx

	binds         map[string]runtime.Value // generic instantiation: type-param name -> *TypeDef
	results       []ast.Expr               // declared result types, parallel to NamedSlots order
	labels        map[string]*labelInfo
	pendingGotos  []pendingGoto
	pendingLabels []*labelInfo // labels waiting to be claimed by a construct
	falls         *[]int       // fallthrough jump sites in the current case body

	// symName is the enclosing function's Go-style symbol name
	// ("main.main"); litCount numbers its func literals so a literal
	// spells "main.main.func1" like the toolchain names it, and one
	// nested in that (inLit) "main.main.func1.1".
	symName string
	inLit   bool
	// calledLit is the literal the call being compiled calls directly.
	calledLit *ast.FuncLit
	litCount  int

	// strictLazy makes every indexed-fact query run under
	// semantics.IndexedOnly: what is not already indexed comes back
	// Deferred — compilation never triggers an indexing build.
	strictLazy bool

	// opTypDepth bounds staticOpTyp's recursion through package-level
	// var/const initializers (a named cycle would not terminate).
	opTypDepth int

	// viewRead is the conversion noteViewRead marked, until it compiles.
	viewRead *ast.CallExpr
	// viewKept is the same for the conversion noteViewKept marked.
	viewKept *ast.CallExpr
	// body is the function's body, nil in a function literal.
	body *ast.BlockStmt
	// evalBody is body for a function literal as well.
	evalBody *ast.BlockStmt
	// loose is the cached result of looseNames.
	loose map[string]looseness
	// reassigned is the cached result of reassignedNames.
	reassigned map[string]bool

	// namedDepth bounds namedIdentOf on aliases that name each other.
	namedDepth int

	// deferCallTemps maps a hoist scratch name to its undecidable member
	// call — `p.T(x)` under IndexedOnly, where conversion-vs-call is a
	// run-time question: the ident emits the member-shape branch
	// instead of a plain local load.
	deferCallTemps map[string]*deferredCallTemp
	// sawDeferred records that the last fact check (isConstExpr,
	// certainlyNonConst) hit a deferred package member — the caller
	// emits the CallSite variant instead of guessing. Cleared before
	// each check.
	sawDeferred bool

	// pkgScopeFold marks a const fold as resolving in package scope:
	// a package-level var's initializer re-derives its literal's shape
	// at the Sizeof call site, whose local bindings must not shadow
	// the names the decl's keys mean.
	pkgScopeFold bool

	// pkgScopeTyp, when non-nil, makes typeExpr resolve the emitted
	// type in package scope — under the file a package decl spelled
	// it in — because the typedef re-derived from a package var spec
	// at a use site whose locals (and local type decls) must not
	// shadow the decl's names.
	pkgScopeTyp *syntax.File

	// spreadTuple arms the next emitted call as a legitimate
	// result-tuple spread — a lone `f(g())` argument, `return g()`,
	// or `x, y := g()` — so the OpRejectTuple every call otherwise
	// appends is skipped. call() latches and clears it on entry, so
	// the call's own argument emissions are never suppressed.
	spreadTuple bool

	// synthImports binds qualifier identifiers minted by
	// synthImportName to their import refs: an operand or type
	// expression re-scoped through a foreign package's file refers to
	// that package's own imports, which the caller may not import at
	// all — caller-import rewriting cannot express that, so the minted
	// qualifier carries the ref itself. ".imp:" can never collide
	// with a declared identifier.
	synthImports map[string]*runtime.ImportRef

	// iotaVal is the const spec index while compiling a const spec's
	// values; -1 elsewhere. `iota` reads emit the constant — the hidden
	// local backing it materializes to int64 in storage, which would
	// drag a float-constant expression into the float64 domain.
	iotaVal int

	// synthSeq numbers every compiler-synthesized local name. Hoisted
	// call-argument scratch slots, invented param/receiver names and
	// iterator/tag/select scratch slots all mint through c.fresh, so a
	// $-name can never collide with one still live in the same scope —
	// the class of bug where a nested call's $argN overwrote the outer
	// call's (#118).
	synthSeq int
}

// keepSynthImports pins this compilation's minted import refs to the
// finished chunk. The process-wide lookup registry holds them weakly so
// dropped sessions can collect; the chunk is the strong owner for as
// long as its code can still resolve one of the minted qualifiers.
func (c *compiler) keepSynthImports() {
	if len(c.synthImports) != 0 {
		c.ch.Keeps = append(c.ch.Keeps, c.synthImports)
	}
}

// finishChunk completes a compiled chunk's shape metadata and owns its
// minted imports before publication. Keeping this in one place also makes
// every compilation path apply the same classification hook.
func (c *compiler) finishChunk() *bytecode.Chunk {
	c.ch.NLocals = c.fs.nlocals
	c.ch.Upvals = c.fs.upvals
	c.ch.Boxed = c.fs.boxedSlice()
	c.keepSynthImports()
	fuse(c.ch)
	spike.NoteChunkClassified(c.ch.Boxed)
	return c.ch
}

// fresh mints a synthetic local name unique across the whole
// compilation: c.fresh("$arg") -> "$arg3". Numbering all $-names from
// one sequence is the simplest way to keep every synthesized slot
// distinct regardless of which construct produced it.
func (c *compiler) fresh(base string) string {
	name := fmt.Sprintf("%s%d", base, c.synthSeq)
	c.synthSeq++
	return name
}

func (c *compiler) emit(op bytecode.Op, a, b int, pos token.Pos) int {
	ins := bytecode.Instruction{Op: op, A: int32(a), B: int32(b), C: -1, Pos: pos}
	if op == bytecode.OpGlobal || op == bytecode.OpSelect || op == bytecode.OpSelectCall || op == bytecode.OpFieldRef || op == bytecode.OpInstantiate || op == bytecode.OpSwitch {
		// C names the instruction's resolution cache (bytecode.GlobalSite).
		ins.C = int32(len(c.ch.Sites))
		c.ch.Sites = append(c.ch.Sites, &bytecode.GlobalSite{})
	}
	c.ch.Code = append(c.ch.Code, ins)
	return len(c.ch.Code) - 1
}

// emitDerefSite emits OpDeref carrying a select site: a read through
// a field ref resolves the member through the site cache like
// OpSelect — `x.f++` and `x.f op= y` don't re-resolve per hit.
func (c *compiler) emitDerefSite(pos token.Pos) int {
	i := c.emit(bytecode.OpDeref, 0, 0, pos)
	c.ch.Code[i].C = int32(len(c.ch.Sites))
	c.ch.Sites = append(c.ch.Sites, &bytecode.GlobalSite{})
	return i
}

func (c *compiler) emit3(op bytecode.Op, a, b, cc int, pos token.Pos) int {
	i := c.emit(op, a, b, pos)
	c.ch.Code[i].C = int32(cc)
	return i
}

func (c *compiler) patchA(i, target int) { c.ch.Code[i].A = int32(target) }

func (c *compiler) trap(pos token.Pos, format string, args ...any) int {
	return c.trapCode(pos, runtime.TrapCodeRuntime, format, args...)
}

func (c *compiler) trapCode(pos token.Pos, code runtime.TrapCode, format string, args ...any) int {
	return c.emit(bytecode.OpTrap, c.constIdx(runtime.TrapSpec{Code: code, Reason: fmt.Sprintf(format, args...)}), 0, pos)
}

func (c *compiler) constIdx(v any) int {
	c.ch.Consts = append(c.ch.Consts, v)
	return len(c.ch.Consts) - 1
}

func (c *compiler) nameIdx(s string) int { return c.constIdx(s) }

// Func compiles fn.Decl into fn.Chunk.
func Func(fn *runtime.Function) error { return funcStrict(fn, false) }

// FuncStrict is [Func] under strict lazy compilation ([WithStrictLazyCompile]
// on the engine): every indexed-fact query runs IndexedOnly, so a package
// not yet indexed defers instead of building at compile time.
func FuncStrict(fn *runtime.Function) error { return funcStrict(fn, true) }

func funcStrict(fn *runtime.Function, strict bool) error {
	return compileFuncStrict(fn, strict, nil)
}

// HostFunc compiles fn.Decl, which declares a method with named parameters,
// with a call of impl in place of its body: impl gets the receiver and the
// arguments and returns the results.
func HostFunc(fn *runtime.Function, impl *runtime.BuiltinFunc) error {
	return compileFuncStrict(fn, false, impl)
}

// hostCall emits return impl(receiver, parameters...).
func (c *compiler) hostCall(d *ast.FuncDecl, impl *runtime.BuiltinFunc) {
	callee := &ast.Ident{Name: c.fresh("$host"), NamePos: d.Pos()}
	c.emit(bytecode.OpConst, c.constIdx(impl), 0, d.Pos())
	c.emit(bytecode.OpNewLocal, c.fs.declare(callee.Name, d.Pos()), 0, d.Pos())
	call := &ast.CallExpr{Fun: callee, Lparen: d.Pos(), Rparen: d.Pos()}
	for _, l := range []*ast.FieldList{d.Recv, d.Type.Params} {
		for _, f := range l.List {
			for _, n := range f.Names {
				call.Args = append(call.Args, &ast.Ident{Name: n.Name, NamePos: d.Pos()})
			}
		}
	}
	c.stmt(&ast.ReturnStmt{Return: d.Pos(), Results: []ast.Expr{call}})
}

// emitImplicitReturn emits the function body's fallthrough epilogue. Go
// rejects a result-bearing body that can fall off the end; lazy compilation
// reports it as a runtime trap instead. Valid terminating statements never
// reach the trap, so a conservative termination proof is safe: false merely
// leaves an unreachable trap after shapes this helper does not recognize.
func (c *compiler) emitImplicitReturn(fn *runtime.Function, nresults int) {
	if fn.Decl.Body != nil && nresults > 0 && !stmtListTerminates(fn.Decl.Body.List) {
		c.trap(fn.Decl.End(), "missing return")
		return
	}
	c.emit(bytecode.OpReturn, nresults, 0, fn.Decl.End())
}

func stmtListTerminates(list []ast.Stmt) bool {
	for i := len(list) - 1; i >= 0; i-- {
		if _, empty := list[i].(*ast.EmptyStmt); !empty {
			return stmtTerminates(list[i])
		}
	}
	return false
}

func stmtTerminates(st ast.Stmt) bool {
	switch s := st.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BlockStmt:
		return stmtListTerminates(s.List)
	case *ast.LabeledStmt:
		return stmtTerminates(s.Stmt)
	case *ast.IfStmt:
		return s.Else != nil && stmtTerminates(s.Body) && stmtTerminates(s.Else)
	case *ast.ForStmt:
		return s.Cond == nil && !containsBreak(s.Body)
	}
	return false
}

// containsBreak is deliberately conservative: it treats breaks inside nested
// loops and switches as if they belonged to the outer loop. That can leave a
// dead trap after a valid infinite loop, but never accepts a missing return.
func containsBreak(st ast.Stmt) bool {
	found := false
	ast.Inspect(st, func(n ast.Node) bool {
		if found {
			return false
		}
		if br, ok := n.(*ast.BranchStmt); ok && br.Tok == token.BREAK {
			found = true
		}
		return true
	})
	return found
}

// compileFuncStrict compiles fn, with a call of host for its body unless
// host is nil.
func compileFuncStrict(fn *runtime.Function, strict bool, host *runtime.BuiltinFunc) error {
	spike.EnterCompile()
	defer spike.LeaveCompile()
	c := &compiler{pkg: fn.Pkg, file: fn.File, fs: newFScope(nil), ch: &bytecode.Chunk{Name: fn.Name}, labels: map[string]*labelInfo{}, binds: fn.Binds, symName: fn.Name, iotaVal: -1, strictLazy: strict}
	if fn.Pkg != nil {
		c.symName = fn.Pkg.Name + "." + fn.Name
		if fn.Recv != "" {
			// method symbol names carry the receiver Go-style —
			// `pkg.(*T).m` — so a funclit inside a method spells
			// `pkg.(*T).m.funcN` like the toolchain's.
			recv := fn.Recv
			if fn.PtrRecv {
				recv = "(*" + recv + ")"
			}
			c.symName = fn.Pkg.Name + "." + recv + "." + strings.TrimPrefix(fn.Name, fn.Recv+".")
		}
	}
	c.fs.pushBlock()

	// Params (and the receiver for methods) are pre-bound by the VM into
	// slots 0..NParams-1; they are only declared here, not re-created.
	var coerces []paramCoerce // declared-type coercions for the prologue
	nparams := 0
	if fn.Decl.Recv != nil {
		recv := c.fresh("$recv")
		var recvType ast.Expr
		if len(fn.Decl.Recv.List) > 0 {
			if len(fn.Decl.Recv.List[0].Names) > 0 {
				recv = fn.Decl.Recv.List[0].Names[0].Name
			}
			recvType = c.recvTypeExpr(fn.Decl.Recv.List[0].Type)
		}
		rpos := token.NoPos
		if len(fn.Decl.Recv.List[0].Names) > 0 {
			rpos = fn.Decl.Recv.List[0].Names[0].Pos()
		} else if recvType != nil {
			rpos = recvType.Pos()
		}
		slot := c.fs.declare(recv, rpos)
		nparams++
		if recvType != nil {
			coerces = append(coerces, paramCoerce{slot: slot, typ: recvType})
			c.fs.noteDeclTyp(recv, c.declTypCanon(recvType), nil)
		}
	}
	if fn.Decl.Type.Params != nil {
		for _, field := range fn.Decl.Type.Params.List {
			names := field.Names
			if len(names) == 0 {
				names = []*ast.Ident{{Name: c.fresh("$arg")}}
			}
			for _, n := range names {
				slot := c.fs.declare(n.Name, n.Pos())
				if c.isIfaceTypeExpr(field.Type) {
					c.fs.markIface(n.Name)
				}
				coerces = append(coerces, paramCoerce{slot: slot, typ: field.Type})
				c.fs.noteDeclTyp(n.Name, c.declTypCanon(field.Type), nil)
				nparams++
			}
			if _, ok := field.Type.(*ast.Ellipsis); ok {
				c.ch.IsVararg = true
			}
		}
	}
	c.ch.NParams = nparams
	// declared param types coerce the bound args (e.g. a typed nil arg
	// crossing into an interface-typed param boxes it, like Go).
	c.emitParamCoerces(coerces)

	// Named results are local cells initialized to their declared zero
	// (var-style coerce) so a bare `return` under `func f() (r *T)`
	// yields a typed nil, not untyped NIL.
	nresults := 0
	if fn.Decl.Type.Results != nil {
		nresults = runtime.FieldListLen(fn.Decl.Type.Results)
		for _, field := range fn.Decl.Type.Results.List {
			for _, n := range field.Names {
				slot := c.fs.declare(n.Name, n.Pos())
				if c.isIfaceTypeExpr(field.Type) {
					c.fs.markIface(n.Name)
				}
				c.fs.noteDeclTyp(n.Name, c.declTypCanon(field.Type), nil)
				c.ch.NamedSlots = append(c.ch.NamedSlots, slot)
				c.emit(bytecode.OpNil, 0, 0, n.Pos())
				c.emit(bytecode.OpNewLocal, slot, 0, n.Pos())
				c.emitSigTypeCoerce(slot, field.Type, n.Pos())
			}
		}
	}
	c.ch.NResults = nresults
	c.results = syntax.FieldTypes(fn.Decl.Type.Results)

	if host != nil {
		c.hostCall(fn.Decl, host)
	} else if fn.Decl.Body != nil {
		// the body's outermost scope is the signature's block — params
		// and named results live beside top-level `:=` names, so
		// `a, b, s := f()` with s a result name assigns, not shadows.
		c.body, c.evalBody = fn.Decl.Body, fn.Decl.Body
		for _, s := range fn.Decl.Body.List {
			c.stmt(s)
		}
		c.resolveGotos()
	} else {
		// a bodiless declaration (//go:linkname stubs, assembly decls)
		// compiles to a no-op returning its declared zero values.
		for _, rt := range c.results {
			c.emit(bytecode.OpNil, 0, 0, fn.Decl.End())
			c.sigTypeExpr(rt)
			c.emit(bytecode.OpCoerceTop, 0, 0, fn.Decl.End())
		}
	}
	c.emitImplicitReturn(fn, nresults)
	fn.Chunk = c.finishChunk()
	return nil
}

// Expr compiles e into a chunk that returns the expression's value. There
// are no locals: free identifiers resolve at run time to imports, package
// globals and builtins. Use [ExprScoped] to resolve names against a running
// function's frame instead.
func Expr(pkg *runtime.Package, file *syntax.File, e ast.Expr) (*bytecode.Chunk, error) {
	return ExprStrict(pkg, file, e, false)
}

// ExprStrict is [Expr] under strict lazy compilation.
func ExprStrict(pkg *runtime.Package, file *syntax.File, e ast.Expr, strict bool) (*bytecode.Chunk, error) {
	spike.EnterCompile()
	defer spike.LeaveCompile()
	c := &compiler{pkg: pkg, file: file, fs: newFScope(nil), ch: &bytecode.Chunk{Name: "<eval>"}, iotaVal: -1, strictLazy: strict}
	c.fs.pushBlock()
	c.expr(e)
	c.emit(bytecode.OpReturn, 1, 0, e.End())
	return c.finishChunk(), nil
}

// ExprScoped is [Expr] with free identifiers resolved against a caller's
// frame, as special forms need: locals and upvals map names to indexes in
// that frame's locals and upvalue tables. The chunk reads and writes the
// caller's live cells.
func ExprScoped(pkg *runtime.Package, file *syntax.File, e ast.Expr, locals, upvals map[string]int) (*bytecode.Chunk, error) {
	return ExprScopedStrict(pkg, file, e, locals, upvals, false)
}

// ExprScopedStrict is [ExprScoped] under strict lazy compilation.
func ExprScopedStrict(pkg *runtime.Package, file *syntax.File, e ast.Expr, locals, upvals map[string]int, strict bool) (*bytecode.Chunk, error) {
	spike.EnterCompile()
	defer spike.LeaveCompile()
	c := &compiler{pkg: pkg, file: file, fs: newFScope(nil), ch: &bytecode.Chunk{Name: "<special-eval>"}, labels: map[string]*labelInfo{}, iotaVal: -1, strictLazy: strict}
	c.fs.pushBlock()
	max := -1
	for name, slot := range locals {
		c.fs.blocks[0][name] = &binding{slot: slot}
		if slot > max {
			max = slot
		}
	}
	c.fs.nlocals = max + 1
	// Pre-seeding upmap both resolves the name and pins the caller's index —
	// find() returns it without consulting the (nil) parent scope.
	for name, i := range upvals {
		c.fs.upmap[name] = i
	}
	c.expr(e)
	c.emit(bytecode.OpReturn, 1, 0, e.End())
	return c.finishChunk(), nil
}
