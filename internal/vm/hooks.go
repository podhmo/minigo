package vm

import (
	"go/ast"
	"go/constant"
	"time"

	"github.com/podhmo/minigo/internal/templatefiles"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// Hooks are the engine-provided services a [VM] needs, set in [VM].H.
// Builtin and Materialize are required to resolve global names; a hook
// whose comment describes nil behavior is optional.
type Hooks struct {
	// Prof, when set, samples script call stacks (see Profiler).
	Prof *Profiler
	// FilePaths is the engine's file policy, for host methods that read
	// files. Nil lets them read none.
	FilePaths templatefiles.Paths
	// Builtin resolves a predeclared name (len, append, int, ...).
	Builtin func(name string) (runtime.Value, bool)
	// BuiltinNames lists the predeclared names Builtin can resolve. It is
	// read only after a global lookup failed, when rendering close-name
	// candidates; nil disables builtin candidates.
	BuiltinNames func() []string
	// Materialize builds the runtime value for a package-level decl
	// (function, type, var, const) on first access.
	Materialize func(pkg *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error)
	// CompileExpr compiles a single expression into a chunk for
	// OpEvalFragment and for constant array lengths such as [N*2]int; the
	// expression sees globals, file imports and builtins but not the
	// caller's locals (see compile.Expr). Nil makes OpEvalFragment trap.
	CompileExpr func(pkg *runtime.Package, file *syntax.File, e ast.Expr) (*bytecode.Chunk, error)
	// ConstEval evaluates a package-scope constant expression without
	// running initializers — the compile-time input to array lengths.
	ConstEval func(pkg *runtime.Package, file *syntax.File, e ast.Expr) (constant.Value, bool)
	// CompileScopedExpr compiles an expression with a caller-scope overlay
	// (name -> caller slot/upval index) for special forms (see
	// compile.ExprScoped). Nil makes a special form's Eval fail.
	CompileScopedExpr func(pkg *runtime.Package, file *syntax.File, e ast.Expr, locals, upvals map[string]int) (*bytecode.Chunk, error)
	// Special resolves a canonical symbol to its special-form handler.
	// Nil makes every special-form call trap.
	Special func(id runtime.SymbolID) (runtime.SpecialFunc, bool)
	// MethodsOf returns the method names callable on a dynamic value
	// (structs: declared + promoted; host values: reflect method set).
	MethodsOf func(v runtime.Value) (map[string]bool, error)
	// MethodSetOf is an optional extended MethodsOf that also reports
	// whether the returned set may be incomplete because an embedded
	// type failed to resolve. Nil falls back to MethodsOf (complete).
	MethodSetOf func(v runtime.Value) (map[string]bool, bool, error)
	// IfaceReqs returns the required method set of an interface typedef.
	IfaceReqs func(td *runtime.TypeDef) (map[string]bool, error)
	// ElemOf returns the element typedef of a container typedef ([]T->T,
	// map[K]V->V, chan T->T, *T->T) — used by elided composite literal
	// elements (`{{1,2}}` inside `[][]int`).
	ElemOf func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// TypeMethods returns the method set of a typedef (declared +
	// promoted; pointer receivers included) — used when an interface
	// satisfaction check must run against a type rather than a value
	// (typed nils in assertions).
	TypeMethods func(td *runtime.TypeDef) (map[string]bool, error)
	// IfaceSigs returns the required methods of an interface typedef
	// that carry a declared signature, as Function shells spelling it
	// in their declaring context. Facade members (MReqs without an
	// AST) are absent and satisfy by name alone. Nil disables
	// signature comparison in interface satisfaction.
	IfaceSigs func(td *runtime.TypeDef) (map[string]*runtime.Function, error)
	// MethodFuncsOf returns the signature-bearing methods callable on
	// a dynamic value — declared and promoted script methods plus
	// synthesized interface members; host reflect methods carry no
	// decl signature, stay absent here and satisfy by name alone.
	MethodFuncsOf func(v runtime.Value) (map[string]*runtime.Function, error)
	// MethodInfoOf computes the whole method set of a dynamic value in
	// one walk — names, signature-bearing funcs and the unsure flag —
	// so a consumer needing several views does not walk per view. Nil
	// falls back to MethodSetOf + MethodFuncsOf.
	MethodInfoOf func(v runtime.Value) (*runtime.MethodSet, error)
	// TypeMethodFuncs is MethodFuncsOf's typedef variant — the
	// declared method set of a type rather than a value.
	TypeMethodFuncs func(td *runtime.TypeDef) (map[string]*runtime.Function, error)
	// TypeMethodInfoOf is MethodInfoOf's typedef variant: the set of
	// the type itself. ptr reports whether the set is computed through
	// a pointer — *T's set includes pointer receivers while T's does
	// not. Selector binding asks with ptr=true: the member walk binds
	// &x where Go's addressability rules allow.
	TypeMethodInfoOf func(td *runtime.TypeDef, ptr bool) (*runtime.MethodSet, error)
	// SigMemo, when set, remembers member signature comparisons across
	// the engine's VMs (see runtime.SigMemo). Nil compares every time.
	SigMemo *runtime.SigMemo
	// Underlying resolves a KindAlias typedef to its underlying typedef.
	Underlying func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// AliasOf resolves a KindAlias typedef to its direct target typedef
	// (one hop — `type A = B` gives B itself, not B's underlying shape).
	AliasOf func(td *runtime.TypeDef) (*runtime.TypeDef, error)
	// FieldTypes returns the declared type of each struct field, parallel
	// to td.Fields (nil entries leave the field zero NIL), so `var s T`
	// materializes typed field zeros like Go.
	FieldTypes func(td *runtime.TypeDef) ([]*runtime.TypeDef, error)
	// ResolveType resolves a type expression in the context of typedef td
	// (its package scope, file imports and generic binds): named types
	// materialize lazily through the index, composite types yield
	// anonymous typedefs. Used for promoted-field lookup, constraint
	// resolution and generalized type inference.
	ResolveType func(td *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, error)
	// FieldPath answers where selector field name lands in the declared
	// struct shape of td — the index-path convention of reflect's
	// Field.Index. decided reports the declaration answered (found:
	// a unique field winner with index set; missing: the name is no
	// field); !decided falls back to the value-level member search.
	// Nil keeps the value walk.
	FieldPath func(td *runtime.TypeDef, name string) (index runtime.FieldPath, found, decided bool)
	// InternTypedef returns the session's canonical descriptor for td's
	// type identity (M4-3c): synthesized typedefs route through it so
	// every path minting the same type hands back the same pointer.
	// Nil means no interning — the synthesized descriptor passes through.
	InternTypedef func(td *runtime.TypeDef) *runtime.TypeDef
	// TypeIDOf computes td's canonical type identity (M4-6b): the key
	// instance caches are built on — two typedefs with the same TypeID
	// name the same type, "?" marks an unidentifiable one. Nil means
	// identity-keyed caches stay cold (the uncached paths run).
	TypeIDOf func(td *runtime.TypeDef) runtime.TypeID
	// DeferredType resolves one deferred fact's type expression under
	// AllowIndex (M4-7a), preserving the expression's full shape — a
	// StarExpr answer stays a pointer where ResolveType strips it. ctx
	// is the site's pinned context or the running frame's
	// (package/file/binds). Nil falls back to ResolveType.
	DeferredType func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, error)
	// DeferredConst answers whether a deferred fact's expression is a
	// constant expression (M4-7c) — the compile side emitted OpConstExpr
	// because a qualified package member's constness needed AllowIndex.
	// ctx is the site's pinned context or the running frame's. Nil makes
	// OpConstExpr answer false.
	DeferredConst func(site *bytecode.CallSite, ctx *runtime.TypeDef) (bool, error)
	// DeferredValueTyp resolves the typedef of a deferred fact's VALUE
	// expression (M4-7c) — `pkg.C` answers the member's declared or
	// inferred type, which a compare gate reads for gc's
	// mismatched-types rejection. The bool reports an untyped-const
	// answer, which a maybe-untyped operand adopts instead of gating.
	// Nil makes OpTypGate run on unchecked.
	DeferredValueTyp func(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, bool, error)
	// HostTwin returns the engine's own typedef for the named host type
	// rt — the source declaration when rt's package is interpreted from
	// source (go/ast), the bound typedef when it is host-bound — or nil
	// when the engine has not loaded rt's package.
	HostTwin func(rt hostbridge.Type) *runtime.TypeDef
	// TimeLocal returns the value of the variable time.Local.
	TimeLocal func() *time.Location
	// Linkname resolves a bodiless function carrying a two-arg
	// `//go:linkname local importpath.symbol` doc directive to the
	// target's callable value — stdlib internals (net/http's
	// readMIMEHeader -> net/textproto's real body) wire their
	// implementation this way. A nil hook, a one-arg directive, or an
	// unresolvable target reports false and the declaration keeps its
	// zero-return shim.
	Linkname func(vc runtime.ScriptCaller, fn *runtime.Function) (runtime.Value, bool, error)
	// ReflectType returns a typedef as the script's reflect.Type value
	// (see runtime.TypeReflector). Nil means there is no reflect facade.
	ReflectType func(td *runtime.TypeDef) runtime.Value
	// HostErr boxes a script error value as a host error that keeps the
	// script value (and its Unwrap/Is/As methods) reachable: a script
	// Write's error handed to host fmt.Fprintf, or a script error passed
	// to a host `error` parameter, comes back to the script as itself.
	// Nil falls back to the scriptIface proxy.
	HostErr       func(vc runtime.MemberCaller, v runtime.Value) error
	CwdAbs        func(string) string          // anchors script paths at the virtual cwd; nil leaves them untouched
	TracebackAbs  func(string) string          // anchors traceback display paths; nil uses CwdAbs
	TracebackMode func() runtime.TracebackMode // explicit traceback mode; empty inherits the environment
}

// FilePaths answers [templatefiles.Of].
func (v *VM) FilePaths() templatefiles.Paths { return v.H.FilePaths }
