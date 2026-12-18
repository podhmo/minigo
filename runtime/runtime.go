// Package runtime exposes the stable host-exchange contract of minigo.
//
// The implementation lives in internal/runtime. This package deliberately
// re-exports the exchange/value, error/trap, special-form, and advanced
// embedding surface. Interpreter implementation helpers (package lifecycle
// mutation, type inference, caches, spelling, and bytecode/index plumbing)
// stay in internal packages and are not part of this contract.
package runtime

import rt "github.com/podhmo/minigo/internal/runtime"

// Type aliases keep script value identity stable across the public facade.
type BoundMethod = rt.BoundMethod
type BuiltinFunc = rt.BuiltinFunc
type CallSite = rt.CallSite
type Cell = rt.Cell
type Chan = rt.Chan
type CompiledChunk = rt.CompiledChunk
type Closure = rt.Closure
type ContentKeyer = rt.ContentKeyer
type DerefRef = rt.DerefRef
type Env = rt.Env
type FieldRef = rt.FieldRef
type Function = rt.Function
type GoValue = rt.GoValue
type HostMarshaler = rt.HostMarshaler
type HostPtrRef = rt.HostPtrRef
type IfaceNil = rt.IfaceNil
type ImplicitIndex = rt.ImplicitIndex
type IndexedDecl = rt.IndexedDecl
type ImportRef = rt.ImportRef
type IndexRef = rt.IndexRef
type Iterator = rt.Iterator
type Map = rt.Map
type MapWalk = rt.MapWalk
type Named = rt.Named
type Nil = rt.Nil
type Package = rt.Package
type PackageIndex = rt.PackageIndex
type PackageImage = rt.PackageImage
type PackageInstance = rt.PackageInstance
type Panic = rt.Panic
type PanicNilError = rt.PanicNilError
type PlainError = rt.PlainError
type QuotedCall = rt.QuotedCall
type RuntimeError = rt.RuntimeError
type ScriptBoxed = rt.ScriptBoxed
type ScriptCaller = rt.ScriptCaller
type ScriptMethoder = rt.ScriptMethoder
type SelArm = rt.SelArm
type SeqSource = rt.SeqSource
type Slice = rt.Slice
type SpecialContext = rt.SpecialContext
type SpecialFunc = rt.SpecialFunc
type Spread = rt.Spread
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

// Function-value aliases preserve exact signatures without duplicating wrappers.
var (
	DeepUnwrap          = rt.DeepUnwrap
	ErrorOf             = rt.ErrorOf
	HostScalarOf        = rt.HostScalarOf
	HostStructTagged    = rt.HostStructTagged
	IsNilIface          = rt.IsNilIface
	PanicPrintString    = rt.PanicPrintString
	SetRef              = rt.SetRef
	TrapDrainsDefers    = rt.TrapDrainsDefers
	UnwrapKey           = rt.UnwrapKey
	NewEnv              = rt.NewEnv
	NewMap              = rt.NewMap
	ByteValue           = rt.ByteValue
	Tag                 = rt.Tag
	BoundsPanic         = rt.BoundsPanic
	CloseNilChanPanic   = rt.CloseNilChanPanic
	NilDerefPanic       = rt.NilDerefPanic
	PlainPanic          = rt.PlainPanic
	RuntimePanic        = rt.RuntimePanic
	RuntimePanicKind    = rt.RuntimePanicKind
	BytesOf             = rt.BytesOf
	StructOf            = rt.StructOf
	BasicTypedef        = rt.BasicTypedef
	BoxedNilTyp         = rt.BoxedNilTyp
	IfaceTaggedNil      = rt.IfaceTaggedNil
	NilDeclaredTyp      = rt.NilDeclaredTyp
	TagOf               = rt.TagOf
	CanonicalKey        = rt.CanonicalKey
	Copy                = rt.Copy
	Deref               = rt.Deref
	DerefValue          = rt.DerefValue
	HostNamedPayload    = rt.HostNamedPayload
	HostNamedScalar     = rt.HostNamedScalar
	HostPointeeCopy     = rt.HostPointeeCopy
	HostStructCopy      = rt.HostStructCopy
	HostStructSnapshot  = rt.HostStructSnapshot
	HostValueStructCopy = rt.HostValueStructCopy
	IfaceKeyOf          = rt.IfaceKeyOf
	IfaceMember         = rt.IfaceMember
	OpaqueKey           = rt.OpaqueKey
	OpaqueKeyOrig       = rt.OpaqueKeyOrig
	TryOpaqueKey        = rt.TryOpaqueKey
	Unwrap              = rt.Unwrap
	Zero                = rt.Zero
	NewWalk             = rt.NewWalk
)
