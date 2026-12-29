package stdlib

import (
	"fmt"
	"go/constant"
	"math"
	"math/bits"
	"strings"
	"sync/atomic"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// asmImpls wires host implementations to bodiless stdlib declarations —
// the //go:noescape assembly stubs whose "body" is a .s file the
// interpreter cannot run. Without them the decl compiles to the
// zero-return shim and, e.g., math/big's nat.add silently yields an
// empty nat (new(big.Int).Add printed 0). The substitution happens at
// materialize time (materializeOne) so every call form — direct,
// deferred, func value — sees the host impl like a normal builtin.
//
// Each entry implements the documented Go contract of the assembly
// primitive: slices arrive as script *runtime.Slice (elements int64,
// Word-sized), writes go through to the shared backing array exactly
// like the asm does to the caller's array.
// The bodiless decls are math/big's vector primitives: addVV, subVV,
// lshVU, rshVU, mulAddVWW, addMulVVWW (arith_decl.go, //go:noescape).
// addVW/subVW/shlVU/addMulVVW/divWVW keep Go bodies — the substitute
// only fires when the decl has no body, so listing extra names is
// harmless but the table mirrors the real decl set.
var asmImpls = map[string]func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error){
	"math/big.addVV":             bigAddVV,
	"math/big.subVV":             bigSubVV,
	"math/big.lshVU":             bigLshVU,
	"math/big.rshVU":             bigRshVU,
	"math/big.mulAddVWW":         bigMulAddVWW,
	"math/big.addMulVVWW":        bigAddMulVVWW,
	"internal/chacha8rand.block": chacha8Block,
	// a processor without extensions: the code that asks runs what it has in
	// Go for those, where the assembly for the others cannot run.
	"golang.org/x/sys/cpu.cpuid":                 cpuZeros(4),
	"golang.org/x/sys/cpu.xgetbv":                cpuZeros(2),
	"golang.org/x/sys/cpu.getisar0":              cpuZeros(1),
	"golang.org/x/sys/cpu.getisar1":              cpuZeros(1),
	"golang.org/x/sys/cpu.getmmfr1":              cpuZeros(1),
	"golang.org/x/sys/cpu.getpfr0":               cpuZeros(1),
	"golang.org/x/sys/cpu.getzfr0":               cpuZeros(1),
	"github.com/klauspost/cpuid/v2.asmCpuid":     cpuZeros(4),
	"github.com/klauspost/cpuid/v2.asmCpuidex":   cpuZeros(4),
	"github.com/klauspost/cpuid/v2.asmXgetbv":    cpuZeros(2),
	"github.com/klauspost/cpuid/v2.asmRdtscpAsm": cpuZeros(4),
	"github.com/klauspost/cpuid/v2.asmDarwinHasAVX512": func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return false, nil
	},
	// minigo has no collector of its own to run.
	"runtime/debug.freeOSMemory": func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return runtime.NIL, nil
	},
	// maps.Clone's body asserts the linknamed runtime clone's result.
	"maps.clone": mapsClone,
	// weak's linknamed runtime hooks (pointer.go, one-arg directives):
	// with no GC a weak pointer is its referent, so both are identity.
	"weak.runtime_registerWeakPointer": weakIdentity,
	"weak.runtime_makeStrongFromWeak":  weakIdentity,
	// crypto/internal/fips140's service indicator (indicator.go): the
	// runtime-held per-goroutine flag becomes an interpreter-global —
	// the VM is single-threaded, so one cell matches the contract.
	"crypto/internal/fips140.getIndicator": fipsGetIndicator,
	"crypto/internal/fips140.setIndicator": fipsSetIndicator,
}

// intrinsicImpls are functions whose body is not run: the ones the gc
// compiler replaces, whose body is a panic saying so; crypto primitives that
// reinterpret bytes as words through unsafe.Pointer; the system's random
// source; and arithmetic and scanning that are too slow when interpreted.
var intrinsicImpls = map[string]func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error){
	"crypto/internal/constanttime.boolToUint8": boolToUint8,
	"crypto/internal/fips140/subtle.xorBytes":  xorBytes,
	"crypto/internal/fips140/sha3.keccakF1600": keccakF1600,

	"crypto/internal/fips140/edwards25519/field.feMul":     feMul,
	"crypto/internal/fips140/edwards25519/field.feSquare":  feSquareN,
	"crypto/internal/fips140/edwards25519/field.feSquareN": feSquareN,

	"crypto/internal/fips140/bigmod.addMulVVW":     addMulVVW,
	"crypto/internal/fips140/bigmod.addMulVVW1024": addMulVVWn(1024 / 64),
	"crypto/internal/fips140/bigmod.addMulVVW1536": addMulVVWn(1536 / 64),
	"crypto/internal/fips140/bigmod.addMulVVW2048": addMulVVWn(2048 / 64),

	"crypto/internal/sysrand.Read": sysrandRead,
	"crypto/md5.block":             md5Block,

	"encoding/json/internal/jsonwire.ConsumeWhitespace":   jsonConsumeWhitespace,
	"encoding/json/internal/jsonwire.ConsumeSimpleString": jsonConsumeSimpleString,
}

// intrinsicMethods are the methods, by package path, receiver type and name,
// whose body is not run either. The implementation gets the receiver as the
// first argument.
var intrinsicMethods = map[string]func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error){
	"crypto/internal/fips140/bigmod.Nat.montgomeryMul": natMontgomeryMul,
	"crypto/internal/fips140/bigmod.Nat.shiftIn":       natShiftIn,
	"crypto/internal/fips140/bigmod.Nat.assign":        natAssign,
	"crypto/internal/fips140/bigmod.Nat.add":           natAdd,
	"crypto/internal/fips140/bigmod.Nat.sub":           natSub,
}

// MethodImpl returns the host implementation of the method fn, or nil when
// its body runs.
func MethodImpl(fn *runtime.Function) *runtime.BuiltinFunc {
	if fn.Pkg == nil || fn.Recv == "" {
		return nil
	}
	name := fn.Pkg.Path + "." + fn.Recv + "." + strings.TrimPrefix(fn.Name, fn.Recv+".")
	impl, ok := intrinsicMethods[name]
	if !ok {
		return nil
	}
	return &runtime.BuiltinFunc{Name: name, Fn: impl}
}

func init() {
	for name, f := range fiatFields {
		intrinsicImpls["crypto/internal/fips140/nistec/fiat."+name+"Selectznz"] = f.selectznz
		for op, impl := range map[string]func(a, b []uint64) []uint64{
			"Mul": f.mul, "Square": f.mul, "Add": f.add, "Sub": f.sub,
		} {
			intrinsicImpls["crypto/internal/fips140/nistec/fiat."+name+op] = f.intrinsic(name+op, impl)
		}
	}
}

// boolToUint8 is not constant-time: neither is the interpreter around it.
func boolToUint8(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 1 {
		if b, ok := runtime.Unwrap(args[0]).(bool); ok {
			if b {
				return int64(1), nil
			}
			return int64(0), nil
		}
	}
	return nil, fmt.Errorf("constanttime.boolToUint8: want 1 bool, got %v", args)
}

var fipsIndicator atomic.Uint32

func fipsGetIndicator(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	return int64(fipsIndicator.Load()), nil
}

func fipsSetIndicator(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return runtime.NIL, nil
	}
	if n, ok := runtime.Unwrap(args[0]).(int64); ok {
		fipsIndicator.Store(uint32(n))
	}
	return runtime.NIL, nil
}

// weakIdentity passes an unsafe.Pointer argument straight through —
// weak.runtime_registerWeakPointer/runtime_makeStrongFromWeak under a
// GC-less interpreter: weak.Pointer.Value() reads back what Make stored.
func weakIdentity(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return runtime.NIL, nil
	}
	return args[0], nil
}

// mapsClone is the runtime map clone behind maps.Clone: a shallow copy
// keeping the declared map type (and a named map type's tag).
func mapsClone(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return runtime.NIL, nil
	}
	var clone func(v runtime.Value) runtime.Value
	clone = func(v runtime.Value) runtime.Value {
		switch m := v.(type) {
		case *runtime.Named:
			return &runtime.Named{V: clone(m.V), Typ: m.Typ}
		case *runtime.Map:
			return m.Clone()
		}
		if d, ok := runtime.Deref(v); ok {
			return clone(d)
		}
		return v
	}
	return clone(args[0]), nil
}

// cpuZeros returns an instruction that asks the processor what it can do and
// answers n zeros: nothing.
func cpuZeros(n int) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		if n == 1 {
			return int64(0), nil
		}
		r := make([]runtime.Value, n)
		for i := range r {
			r[i] = int64(0)
		}
		return &runtime.Tuple{Elems: r}, nil
	}
}

// AsmImpl resolves a func declaration the interpreter cannot run — a
// bodiless one, or a compiler intrinsic — to a registered host
// implementation, keyed by package path + name. Called at materialize
// time so the name never reaches a caller as a zero-return Function.
func AsmImpl(pkg *runtime.Package, name string, bodiless bool) (runtime.Value, bool) {
	impls := intrinsicImpls
	if bodiless {
		impls = asmImpls
	}
	impl, ok := impls[pkg.Path+"."+name]
	if first, isSetting := debugSettings[name]; !ok && bodiless && isSetting && pkg.Path == "runtime/debug" {
		impl, ok = debugSetting(first), true
	}
	if !ok && bodiless && pkg.Path == "golang.org/x/sys/unix" {
		// without this the call would seem to succeed
		impl, ok = unixSyscall(name), true
	}
	if !ok {
		return nil, false
	}
	bf := &runtime.BuiltinFunc{Name: pkg.Path + "." + name, Fn: impl}
	if f, ok := bitsFuncs[name]; ok && pkg.Path == "math/bits" {
		bf.Target = f.target
	}
	return bf, true
}

// debugSettings are the setters of runtime/debug for a collector and a stack
// that minigo does not have, with the values they start from.
var debugSettings = map[string]int64{
	"setGCPercent":   100,
	"setMemoryLimit": math.MaxInt64,
	"setMaxStack":    1000000000,
	"setMaxThreads":  10000,
}

// debugSetting is a func(new) old of runtime/debug whose first call returns
// first. Each package object has its own, so sessions do not share them. A
// negative memory limit only asks for the value.
func debugSetting(first int64) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	var now atomic.Int64
	now.Store(first)
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		v := Int64Of(hostbridge.GoNative(args[0]))
		if v < 0 && first == math.MaxInt64 {
			return now.Load(), nil
		}
		return now.Swap(v), nil
	}
}

// md5Block is crypto/md5's block(dig, p): MD5 compression of each
// 64-byte chunk of p into dig.s, matching md5block_generic.go.
func md5Block(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	st := runtime.StructOf(args[0])
	if st == nil || len(st.Fields) == 0 {
		return runtime.NIL, nil
	}
	s := wordElems(st.Fields[0])
	p := wordElems(args[1])
	if len(s) < 4 {
		return runtime.NIL, nil
	}
	a, b, c, d := uint32(wordOf(s[0])), uint32(wordOf(s[1])), uint32(wordOf(s[2])), uint32(wordOf(s[3]))
	var x [16]uint32
	for i := 0; i+64 <= len(p); i += 64 {
		for j := 0; j < 16; j++ {
			x[j] = uint32(wordOf(p[i+4*j])) |
				uint32(wordOf(p[i+4*j+1]))<<8 |
				uint32(wordOf(p[i+4*j+2]))<<16 |
				uint32(wordOf(p[i+4*j+3]))<<24
		}
		aa, bb, cc, dd := a, b, c, d
		for j := 0; j < 64; j++ {
			var f, g uint32
			switch j / 16 {
			case 0:
				f = (b & c) | (^b & d)
				g = uint32(j)
			case 1:
				f = (d & b) | (^d & c)
				g = uint32(5*j+1) % 16
			case 2:
				f = b ^ c ^ d
				g = uint32(3*j+5) % 16
			default:
				f = c ^ (b | ^d)
				g = uint32(7*j) % 16
			}
			f += a + md5K[j] + x[g]
			a, d, c, b = d, c, b, b+bits.RotateLeft32(f, md5S[j])
		}
		a, b, c, d = a+aa, b+bb, c+cc, d+dd
	}
	s[0], s[1], s[2], s[3] = int64(a), int64(b), int64(c), int64(d)
	return runtime.NIL, nil
}

var md5S = [64]int{
	7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22,
	5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
	4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
	6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
}

var md5K = [64]uint32{
	0xd76aa478, 0xe8c7b756, 0x242070db, 0xc1bdceee,
	0xf57c0faf, 0x4787c62a, 0xa8304613, 0xfd469501,
	0x698098d8, 0x8b44f7af, 0xffff5bb1, 0x895cd7be,
	0x6b901122, 0xfd987193, 0xa679438e, 0x49b40821,
	0xf61e2562, 0xc040b340, 0x265e5a51, 0xe9b6c7aa,
	0xd62f105d, 0x02441453, 0xd8a1e681, 0xe7d3fbc8,
	0x21e1cde6, 0xc33707d6, 0xf4d50d87, 0x455a14ed,
	0xa9e3e905, 0xfcefa3f8, 0x676f02d9, 0x8d2a4c8a,
	0xfffa3942, 0x8771f681, 0x6d9d6122, 0xfde5380c,
	0xa4beea44, 0x4bdecfa9, 0xf6bb4b60, 0xbebfbc70,
	0x289b7ec6, 0xeaa127fa, 0xd4ef3085, 0x04881d05,
	0xd9d4d039, 0xe6db99e5, 0x1fa27cf8, 0xc4ac5665,
	0xf4292244, 0x432aff97, 0xab9423a7, 0xfc93a039,
	0x655b59c3, 0x8f0ccc92, 0xffeff47d, 0x85845dd1,
	0x6fa87e4f, 0xfe2ce6e0, 0xa3014314, 0x4e0811a1,
	0xf7537e82, 0xbd3af235, 0x2ad7d2bb, 0xeb86d391,
}

// wordElems unwraps a script nat ([]Word) argument to its backing
// elements — Named peels, nil keeps a nil slice.
func wordElems(v runtime.Value) []runtime.Value {
	v = runtime.Unwrap(v)
	switch s := v.(type) {
	case *runtime.Slice:
		return s.Elems()
	case *runtime.TypedNil:
		return nil
	}
	return nil
}

// wordOf reads one integer argument or element of an assembly primitive. An
// argument may be an untyped constant (`lshVU(z, x, 1)`) or a boxed host
// integer; anything that is no integer at all traps, because a zero in its
// place would only make the result wrong.
func wordOf(v runtime.Value) uint64 {
	switch n := runtime.Unwrap(v).(type) {
	case int64:
		return uint64(n)
	case uint64:
		return n
	case float64:
		return uint64(n)
	case *runtime.UConst:
		if u, ok := constant.Uint64Val(n.V); ok && !n.Wrap && n.V.Kind() == constant.Int {
			return u
		}
		return uint64(Int64Of(n))
	case *runtime.GoValue:
		return uint64(Int64Of(n))
	default:
		panic(&runtime.Trap{Reason: fmt.Sprintf("assembly primitive: %T is not an integer", n)})
	}
}

// setWord stores w in an element of a nat, which keeps its declared type:
// reflect.DeepEqual and %#v tell a Word from an int.
func setWord(z *runtime.Value, w uint64) {
	if n, ok := (*z).(*runtime.Named); ok {
		*z = &runtime.Named{Typ: n.Typ, V: int64(w)}
		return
	}
	*z = int64(w)
}

// addVV/subVV stay unmerged on purpose: a shared helper taking the
// limb op as a parameter measured ~24% slower — the indirect call
// defeats inlining on this hot loop (see the dedupe TODO item).
func bigAddVV(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x, y := wordElems(args[0]), wordElems(args[1]), wordElems(args[2])
	var c uint64
	for i := range x {
		var zi uint64
		zi, c = bits.Add64(wordOf(x[i]), wordOf(y[i]), c)
		setWord(&z[i], zi)
	}
	return int64(c), nil
}

func bigSubVV(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x, y := wordElems(args[0]), wordElems(args[1]), wordElems(args[2])
	var c uint64
	for i := range x {
		var zi uint64
		zi, c = bits.Sub64(wordOf(x[i]), wordOf(y[i]), c)
		setWord(&z[i], zi)
	}
	return int64(c), nil
}

func bigLshVU(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x := wordElems(args[0]), wordElems(args[1])
	s := uint(wordOf(args[2]))
	if len(x) == 0 {
		return int64(0), nil
	}
	// From the high end down, as the assembly does: nat.lsh shifts in place
	// with z ahead of x in one array.
	c := wordOf(x[len(x)-1]) >> (64 - s)
	for i := len(x) - 1; i > 0; i-- {
		setWord(&z[i], wordOf(x[i])<<s|wordOf(x[i-1])>>(64-s))
	}
	setWord(&z[0], wordOf(x[0])<<s)
	return int64(c), nil
}

func bigRshVU(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x := wordElems(args[0]), wordElems(args[1])
	s := uint(wordOf(args[2]))
	if len(x) == 0 {
		return int64(0), nil
	}
	// From the low end up: nat.rsh shifts in place with z behind x.
	c := wordOf(x[0]) << (64 - s)
	for i := range len(x) - 1 {
		setWord(&z[i], wordOf(x[i])>>s|wordOf(x[i+1])<<(64-s))
	}
	setWord(&z[len(x)-1], wordOf(x[len(x)-1])>>s)
	return int64(c), nil
}

func bigMulAddVWW(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x := wordElems(args[0]), wordElems(args[1])
	y, c := wordOf(args[2]), wordOf(args[3])
	for i := range x {
		hi, lo := bits.Mul64(wordOf(x[i]), y)
		var zi, cc uint64
		zi, cc = bits.Add64(lo, c, 0)
		setWord(&z[i], zi)
		c = hi + cc
	}
	return int64(c), nil
}

// addMulVVWW sets z = x + y*m + a (z may alias x or y), per arith_decl.go.
func bigAddMulVVWW(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	z, x, y := wordElems(args[0]), wordElems(args[1]), wordElems(args[2])
	m, c := wordOf(args[3]), wordOf(args[4])
	for i := range x {
		hi, lo := bits.Mul64(wordOf(y[i]), m)
		lo, cc := bits.Add64(lo, c, 0)
		var zi, c2 uint64
		zi, c2 = bits.Add64(wordOf(x[i]), lo, 0)
		setWord(&z[i], zi)
		c = hi + cc + c2
	}
	return int64(c), nil
}
