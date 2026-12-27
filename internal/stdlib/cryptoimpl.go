package stdlib

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/bits"

	"github.com/podhmo/minigo/internal/runtime"
)

// xorBytes is subtle's xorBytes(dst, x, y *byte, n int): dst = x ^ y for
// the n bytes the pointers start at.
func xorBytes(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("subtle.xorBytes: want 4 arguments, got %d", len(args))
	}
	var views [3]*runtime.Slice
	for i := range views {
		view, err := UnsafeSlice(args[i], args[3], nil)
		if err != nil {
			return nil, err
		}
		if view == nil { // n is 0
			return runtime.NIL, nil
		}
		views[i] = view
	}
	dst, x, y := views[0], views[1], views[2]
	for i := range dst.Len() {
		dst.SetElem(i, int64(byte(wordOf(x.Elem(i))^wordOf(y.Elem(i)))))
	}
	return runtime.NIL, nil
}

// keccakF1600 is sha3's keccakF1600(a *[200]byte): the Keccak-f[1600]
// permutation of FIPS 202 over 25 little-endian lanes.
func keccakF1600(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	var state *runtime.Slice
	if len(args) == 1 {
		if v, ok := runtime.DerefValue(args[0]); ok {
			state, _ = runtime.Unwrap(v).(*runtime.Slice)
		}
	}
	if state == nil || state.Len() != 200 {
		return nil, fmt.Errorf("sha3.keccakF1600: want a *[200]byte, got %v", args)
	}
	var a [25]uint64 // lane (x, y) is a[x+5*y]
	for i := range state.Len() {
		a[i/8] |= uint64(byte(wordOf(state.Elem(i)))) << (i % 8 * 8)
	}
	lfsr := byte(1)
	for range 24 {
		// theta
		var c [5]uint64
		for i, lane := range a {
			c[i%5] ^= lane
		}
		for i := range a {
			a[i] ^= c[(i+4)%5] ^ bits.RotateLeft64(c[(i+1)%5], 1)
		}
		// rho and pi
		x, y, lane := 1, 0, a[1]
		for t := range 24 {
			x, y = y, (2*x+3*y)%5
			a[x+5*y], lane = bits.RotateLeft64(lane, (t+1)*(t+2)/2), a[x+5*y]
		}
		// chi
		for row := 0; row < 25; row += 5 {
			r := [5]uint64(a[row : row+5])
			for x := range r {
				a[row+x] = r[x] ^ (^r[(x+1)%5] & r[(x+2)%5])
			}
		}
		// iota: the round constant's bits come from an LFSR
		for j := range 7 {
			if lfsr&1 != 0 {
				a[0] ^= 1 << (1<<j - 1)
			}
			carry := lfsr >> 7
			lfsr = lfsr<<1 ^ carry*0x71
		}
	}
	for i := range state.Len() {
		state.SetElem(i, int64(byte(a[i/8]>>(i%8*8))))
	}
	return runtime.NIL, nil
}

// feMul is edwards25519/field's feMul(v, a, b *Element): v = a * b modulo
// 2^255-19. An Element holds five 51-bit limbs, least significant first.
func feMul(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("field.feMul: want 3 arguments, got %d", len(args))
	}
	a, err := feLimbs(args[1])
	if err != nil {
		return nil, err
	}
	b, err := feLimbs(args[2])
	if err != nil {
		return nil, err
	}
	return runtime.NIL, setFeLimbs(args[0], feProduct(a, b))
}

// feSquareN is field's feSquareN(v, a *Element, n int), v = a^(2^n), and
// feSquare(v, a *Element), which is the same for n = 1.
func feSquareN(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	n := uint64(1)
	switch len(args) {
	case 2:
	case 3:
		n = wordOf(args[2])
	default:
		return nil, fmt.Errorf("field.feSquareN: want 2 or 3 arguments, got %d", len(args))
	}
	a, err := feLimbs(args[1])
	if err != nil {
		return nil, err
	}
	for range n {
		a = feProduct(a, a)
	}
	return runtime.NIL, setFeLimbs(args[0], a)
}

func feLimbs(v runtime.Value) (l [5]uint64, err error) {
	st := runtime.StructOf(v)
	if st == nil || len(st.Fields) != len(l) {
		return l, fmt.Errorf("field: want an *Element, got %T", v)
	}
	for i := range l {
		l[i] = wordOf(st.Fields[i])
	}
	return l, nil
}

func setFeLimbs(v runtime.Value, l [5]uint64) error {
	st := runtime.StructOf(v)
	if st == nil || len(st.Fields) != len(l) {
		return fmt.Errorf("field: want an *Element, got %T", v)
	}
	for i := range l {
		st.Fields[i] = int64(l[i])
	}
	return nil
}

// feProduct multiplies limbs of at most 52 bits and carries once, so the
// limbs of the result have at most 52 bits as well.
func feProduct(a, b [5]uint64) [5]uint64 {
	const mask = 1<<51 - 1
	var r, carry [5]uint64
	for k := range r {
		var hi, lo uint64
		for i := range a {
			x := a[i]
			if i > k { // a limb beyond 2^255 wraps around as 19 times itself
				x *= 19
			}
			h, l := bits.Mul64(x, b[(k-i+5)%5])
			var c uint64
			lo, c = bits.Add64(lo, l, 0)
			hi, _ = bits.Add64(hi, h, c)
		}
		r[k], carry[k] = lo&mask, hi<<13|lo>>51
	}
	for range 2 {
		var next [5]uint64
		for k := range r {
			c := carry[(k+4)%5]
			if k == 0 {
				c *= 19
			}
			r[k] += c
		}
		for k := range r {
			next[k] = r[k] >> 51
			r[k] &= mask
		}
		carry = next
	}
	r[0] += carry[4] * 19
	for k := 1; k < len(r); k++ {
		r[k] += carry[k-1]
	}
	return r
}

// systemRandom is the default source of crypto/rand. A program embedding
// minigo can replace rand.Reader later, which must not reach the source below
// it.
var systemRandom = rand.Reader

// sysrandRead is crypto/internal/sysrand's Read(b []byte), which reads the
// system's random source and does not fail.
func sysrandRead(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("sysrand.Read: want 1 argument, got %d", len(args))
	}
	s, ok := runtime.Unwrap(args[0]).(*runtime.Slice)
	if !ok {
		if _, isNil := runtime.Unwrap(args[0]).(*runtime.TypedNil); isNil {
			return runtime.NIL, nil
		}
		return nil, fmt.Errorf("sysrand.Read: want a []byte, got %T", args[0])
	}
	b := make([]byte, s.Len())
	if _, err := io.ReadFull(systemRandom, b); err != nil {
		return nil, fmt.Errorf("sysrand.Read: %w", err)
	}
	for i, x := range b {
		s.SetElem(int64(i), int64(x))
	}
	return runtime.NIL, nil
}

// addMulVVW is bigmod's addMulVVW(z, x []uint, y uint) (carry uint):
// z += x * y. RSA spends nearly all its time here.
func addMulVVW(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("bigmod.addMulVVW: want 3 arguments, got %d", len(args))
	}
	z, x := wordElems(args[0]), wordElems(args[1])
	y, carry := wordOf(args[2]), uint64(0)
	x = x[:len(z)]
	for i := range z {
		hi, lo := bits.Mul64(wordOf(x[i]), y)
		var c uint64
		lo, c = bits.Add64(lo, wordOf(z[i]), 0)
		hi += c
		lo, c = bits.Add64(lo, carry, 0)
		carry = hi + c
		z[i] = int64(lo)
	}
	return int64(carry), nil
}

// p384Limbs is a field element of P-384, least significant limb first. The
// functions below take and return the reduced form that nistec/fiat keeps
// its elements in.
type p384Limbs [6]uint64

// p384Prime is 2^384 - 2^128 - 2^96 + 2^32 - 1.
var p384Prime = p384Limbs{1<<32 - 1, 0xffffffff << 32, 1<<64 - 2, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1}

// p384Op makes fiat's function f(out, args... *[6]uint64) from op. A
// function of one argument passes it twice.
func p384Op(name string, op func(a, b p384Limbs) p384Limbs) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		var views [3][]runtime.Value
		if len(args) != 2 && len(args) != 3 {
			return nil, fmt.Errorf("fiat.%s: want 2 or 3 arguments, got %d", name, len(args))
		}
		for i := range views {
			v, ok := runtime.DerefValue(args[min(i, len(args)-1)])
			if ok {
				views[i] = wordElems(v)
			}
			if len(views[i]) != len(p384Limbs{}) {
				return nil, fmt.Errorf("fiat.%s: want a *[6]uint64, got %T", name, args[min(i, len(args)-1)])
			}
		}
		var a, b p384Limbs
		for i := range a {
			a[i], b[i] = wordOf(views[1][i]), wordOf(views[2][i])
		}
		for i, w := range op(a, b) {
			views[0][i] = int64(w)
		}
		return runtime.NIL, nil
	}
}

// p384Mul is the Montgomery product a * b / 2^384 modulo the prime.
func p384Mul(a, b p384Limbs) p384Limbs {
	var t [8]uint64
	addMul := func(x p384Limbs, y uint64) {
		var carry uint64
		for j, w := range x {
			hi, lo := bits.Mul64(w, y)
			var c uint64
			lo, c = bits.Add64(lo, t[j], 0)
			hi += c
			t[j], c = bits.Add64(lo, carry, 0)
			carry = hi + c
		}
		var c uint64
		t[6], c = bits.Add64(t[6], carry, 0)
		t[7] += c
	}
	for _, y := range b {
		addMul(a, y)
		addMul(p384Prime, t[0]*(1<<32+1)) // makes t[0] zero
		copy(t[:], t[1:])
		t[7] = 0
	}
	return p384Reduce(p384Limbs(t[:6]), t[6])
}

func p384Add(a, b p384Limbs) p384Limbs {
	var c uint64
	for i := range a {
		a[i], c = bits.Add64(a[i], b[i], c)
	}
	return p384Reduce(a, c)
}

func p384Sub(a, b p384Limbs) p384Limbs {
	d, borrow := p384SubLimbs(a, b)
	if borrow == 0 {
		return d
	}
	var c uint64
	for i := range d {
		d[i], c = bits.Add64(d[i], p384Prime[i], c)
	}
	return d
}

// p384Reduce subtracts the prime from a + high*2^384 once if it is not
// smaller.
func p384Reduce(a p384Limbs, high uint64) p384Limbs {
	if d, borrow := p384SubLimbs(a, p384Prime); high >= borrow {
		return d
	}
	return a
}

func p384SubLimbs(a, b p384Limbs) (d p384Limbs, borrow uint64) {
	for i := range a {
		d[i], borrow = bits.Sub64(a[i], b[i], borrow)
	}
	return d, borrow
}
