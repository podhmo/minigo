// Package runtime exposes the stable host-exchange contract of minigo.
//
// The implementation lives in internal/runtime. This package deliberately
// re-exports the exchange/value, error/trap, special-form, and advanced
// embedding surface. Interpreter implementation helpers (package lifecycle
// mutation, type inference, caches, spelling, and bytecode/index plumbing)
// stay in internal packages and are not part of this contract.
package runtime

import (
	"go/ast"
	"reflect"

	rt "github.com/podhmo/minigo/internal/runtime"
)

// Type aliases keep script value identity stable across the public facade.
type BoundMethod = rt.BoundMethod
type BuiltinFunc = rt.BuiltinFunc
type Cell = rt.Cell
type Chan = rt.Chan
type CompiledChunk = rt.CompiledChunk
type Closure = rt.Closure
type ContentKeyer = rt.ContentKeyer
type DerefRef = rt.DerefRef
type ExitRequest = rt.ExitRequest
type FieldRef = rt.FieldRef
type Function = rt.Function
type GoValue = rt.GoValue
type HostMarshaler = rt.HostMarshaler
type HostPtrRef = rt.HostPtrRef
type IfaceNil = rt.IfaceNil
type IndexedDecl = rt.IndexedDecl
type IndexRef = rt.IndexRef
type Iterator = rt.Iterator
type Map = rt.Map
type MapWalk = rt.MapWalk
type Named = rt.Named
type Nil = rt.Nil
type Package = rt.Package
type PackageIndex = rt.PackageIndex
type PackageImage = rt.PackageImage
type Panic = rt.Panic
type PanicNilError = rt.PanicNilError
type PlainError = rt.PlainError
type QuotedCall = rt.QuotedCall
type RuntimeError = rt.RuntimeError
type ScriptBoxed = rt.ScriptBoxed
type ScriptCaller = rt.ScriptCaller
type ScriptMethoder = rt.ScriptMethoder
type SeqSource = rt.SeqSource
type Slice = rt.Slice
type SpecialContext = rt.SpecialContext
type SpecialFunc = rt.SpecialFunc
type State = rt.State
type Struct = rt.Struct
type SymbolID = rt.SymbolID
type Task = rt.Task
type TracebackFrame = rt.TracebackFrame
type TracebackMode = rt.TracebackMode
type Trap = rt.Trap
type TrapCode = rt.TrapCode
type Tuple = rt.Tuple
type TypeAssertionError = rt.TypeAssertionError
type TypeDef = rt.TypeDef
type TypeKind = rt.TypeKind
type TypedNil = rt.TypedNil
type UConst = rt.UConst
type UndefinedError = rt.UndefinedError
type VMCaller = rt.VMCaller
type Value = rt.Value
type Walk = rt.Walk

const (
	Parsed                 = rt.Parsed
	Indexed                = rt.Indexed
	Initializing           = rt.Initializing
	Ready                  = rt.Ready
	Failed                 = rt.Failed
	KindStruct             = rt.KindStruct
	KindNamedBasic         = rt.KindNamedBasic
	KindSlice              = rt.KindSlice
	KindArray              = rt.KindArray
	KindMap                = rt.KindMap
	KindFunc               = rt.KindFunc
	KindInterface          = rt.KindInterface
	KindAlias              = rt.KindAlias
	KindChan               = rt.KindChan
	KindPointer            = rt.KindPointer
	TrapCodeRuntime        = rt.TrapCodeRuntime
	TrapCodeUndefined      = rt.TrapCodeUndefined
	TrapCodeUnsupported    = rt.TrapCodeUnsupported
	TrapCodeHostConversion = rt.TrapCodeHostConversion
	TracebackFolded        = rt.TracebackFolded
	TracebackFull          = rt.TracebackFull
)

var (
	NIL = rt.NIL
)

// Forwarding functions keep the facade callable as ordinary functions while
// the implementation stays in internal/runtime.
func DeepUnwrap(v Value) any                        { return rt.DeepUnwrap(v) }
func ErrorOf(v Value) error                         { return rt.ErrorOf(v) }
func HostScalarOf(td *TypeDef, v Value) (any, bool) { return rt.HostScalarOf(td, v) }
func HostStructTagged(v Value) bool                 { return rt.HostStructTagged(v) }
func IsNilIface(v Value) bool                       { return rt.IsNilIface(v) }
func PanicPrintString(p *Panic) string              { return rt.PanicPrintString(p) }
func SetRef(v, val Value) bool                      { return rt.SetRef(v, val) }
func TrapDrainsDefers(tr *Trap) bool                { return rt.TrapDrainsDefers(tr) }
func UnwrapKey(v Value) any                         { return rt.UnwrapKey(v) }
func NewMap(td *TypeDef, ifaceKey bool) *Map        { return rt.NewMap(td, ifaceKey) }
func NewSlice(elems []Value, typ *TypeDef) *Slice   { return rt.NewSlice(elems, typ) }
func NewHostSlice(elems []Value, typ *TypeDef, host reflect.Value) *Slice {
	return rt.NewHostSlice(elems, typ, host)
}
func ByteValue(b byte) *Named                             { return rt.ByteValue(b) }
func Tag(td *TypeDef, v Value) *Named                     { return rt.Tag(td, v) }
func BoundsPanic(i any, n int) *Panic                     { return rt.BoundsPanic(i, n) }
func CloseNilChanPanic() *Panic                           { return rt.CloseNilChanPanic() }
func NilDerefPanic() *Panic                               { return rt.NilDerefPanic() }
func PlainPanic(msg string) *Panic                        { return rt.PlainPanic(msg) }
func RuntimePanic(msg string) *Panic                      { return rt.RuntimePanic(msg) }
func RuntimePanicKind(msg, kind string) *Panic            { return rt.RuntimePanicKind(msg, kind) }
func BytesOf(s string) *Slice                             { return rt.BytesOf(s) }
func StructOf(v Value) *Struct                            { return rt.StructOf(v) }
func BasicTypedef(name string) *TypeDef                   { return rt.BasicTypedef(name) }
func BoxedNilTyp(v Value) *TypeDef                        { return rt.BoxedNilTyp(v) }
func IfaceTaggedNil(v Value) *TypeDef                     { return rt.IfaceTaggedNil(v) }
func NilDeclaredTyp(v Value) *TypeDef                     { return rt.NilDeclaredTyp(v) }
func TagOf(v Value) *TypeDef                              { return rt.TagOf(v) }
func CanonicalKey(v Value) Value                          { return rt.CanonicalKey(v) }
func Copy(v Value) Value                                  { return rt.Copy(v) }
func Deref(v Value) (Value, bool)                         { return rt.Deref(v) }
func DerefValue(v Value) (Value, bool)                    { return rt.DerefValue(v) }
func HostNamedPayload(hv any) (Value, reflect.Type, bool) { return rt.HostNamedPayload(hv) }
func HostNamedScalar(x Value) (Value, reflect.Type, bool) { return rt.HostNamedScalar(x) }
func HostPointeeCopy(v Value) (Value, bool)               { return rt.HostPointeeCopy(v) }
func HostStructCopy(v Value) (Value, bool)                { return rt.HostStructCopy(v) }
func HostStructSnapshot(v Value, wantPtr bool) (Value, bool) {
	return rt.HostStructSnapshot(v, wantPtr)
}
func HostValueStructCopy(v Value) (Value, bool) { return rt.HostValueStructCopy(v) }
func IfaceKeyOf(v Value) Value                  { return rt.IfaceKeyOf(v) }
func OpaqueKey(v Value) Value                   { return rt.OpaqueKey(v) }
func OpaqueKeyOrig(v Value) (Value, bool)       { return rt.OpaqueKeyOrig(v) }
func TryOpaqueKey(v Value) (ck Value, ok bool)  { return rt.TryOpaqueKey(v) }
func Unwrap(v Value) Value                      { return rt.Unwrap(v) }
func Zero(td *TypeDef) Value                    { return rt.Zero(td) }
func NewWalk() *Walk                            { return rt.NewWalk() }

func IndexFuncNames(ix PackageIndex) []string { return rt.IndexFuncNames(ix) }
func LookupIndexedDecl(ix PackageIndex, name string) (IndexedDecl, bool) {
	return rt.LookupIndexedDecl(ix, name)
}
func IndexedDeclFunc(d IndexedDecl) *ast.FuncDecl { return rt.IndexedDeclFunc(d) }
func UConstNative(u *UConst) (Value, error)       { return rt.UConstNative(u) }
