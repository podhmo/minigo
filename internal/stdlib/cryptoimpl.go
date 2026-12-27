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

// addMulVVWn makes bigmod's addMulVVW1024 and the like, which take pointers
// to the first of n words: f(z, x *uint, y uint) (carry uint).
func addMulVVWn(n int64) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("bigmod.addMulVVW: want 3 arguments, got %d", len(args))
		}
		z, err := UnsafeSlice(args[0], n, nil)
		if err != nil {
			return nil, err
		}
		x, err := UnsafeSlice(args[1], n, nil)
		if err != nil {
			return nil, err
		}
		return addMulVVW(vc, []runtime.Value{z, x, args[2]})
	}
}

// residues is the ring of integers modulo an odd number. Its functions take
// and return numbers in the form that nistec/fiat and bigmod keep them in:
// reduced, in the Montgomery domain, least significant limb first.
type residues struct {
	mod []uint64
	inv uint64 // -1/mod modulo 2^64
}

// fiatFields are the prime fields of the NIST curves.
var fiatFields = map[string]residues{
	// 2^224 - 2^96 + 1
	"p224": {[]uint64{1, 0xffffffff << 32, 1<<64 - 1, 1<<32 - 1}, 1<<64 - 1},
	// 2^256 - 2^224 + 2^192 + 2^96 - 1
	"p256": {[]uint64{1<<64 - 1, 1<<32 - 1, 0, 0xffffffff<<32 | 1}, 1},
	// 2^384 - 2^128 - 2^96 + 2^32 - 1
	"p384": {[]uint64{1<<32 - 1, 0xffffffff << 32, 1<<64 - 2, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1}, 1<<32 + 1},
	// 2^521 - 1
	"p521": {[]uint64{
		1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<64 - 1, 1<<9 - 1,
	}, 1},
}

// intrinsic makes fiat's function name(out, args... *[n]uint64) from op. A
// function of one argument passes it twice.
func (r residues) intrinsic(name string, op func(a, b []uint64) []uint64) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		var views [3][]runtime.Value
		if len(args) != 2 && len(args) != 3 {
			return nil, fmt.Errorf("fiat.%s: want 2 or 3 arguments, got %d", name, len(args))
		}
		n := len(r.mod)
		for i := range views {
			v, ok := runtime.DerefValue(args[min(i, len(args)-1)])
			if ok {
				views[i] = wordElems(v)
			}
			if len(views[i]) != n {
				return nil, fmt.Errorf("fiat.%s: want a *[%d]uint64, got %T", name, n, args[min(i, len(args)-1)])
			}
		}
		a, b := make([]uint64, n), make([]uint64, n)
		for i := range a {
			a[i], b[i] = wordOf(views[1][i]), wordOf(views[2][i])
		}
		for i, w := range op(a, b) {
			views[0][i] = int64(w)
		}
		return runtime.NIL, nil
	}
}

// selectznz makes fiat's selectznz(out, cond, a, b): out = a if cond is 0, and
// b otherwise.
func (r residues) selectznz(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("fiat: selectznz wants 4 arguments, got %d", len(args))
	}
	from := args[2]
	if wordOf(args[1]) != 0 {
		from = args[3]
	}
	var views [2][]runtime.Value
	for i, p := range []runtime.Value{args[0], from} {
		if v, ok := runtime.DerefValue(p); ok {
			views[i] = wordElems(v)
		}
		if len(views[i]) != len(r.mod) {
			return nil, fmt.Errorf("fiat: selectznz wants a *[%d]uint64, got %T", len(r.mod), p)
		}
	}
	copy(views[0], views[1])
	return runtime.NIL, nil
}

// mul is the Montgomery product a * b / 2^(64n).
func (r residues) mul(a, b []uint64) []uint64 {
	n := len(r.mod)
	t := make([]uint64, n+2)
	addMul := func(x []uint64, y uint64) {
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
		t[n], c = bits.Add64(t[n], carry, 0)
		t[n+1] += c
	}
	for _, y := range b {
		addMul(a, y)
		addMul(r.mod, t[0]*r.inv) // makes t[0] zero
		copy(t, t[1:])
		t[n+1] = 0
	}
	return r.reduce(t[:n], t[n])
}

func (r residues) add(a, b []uint64) []uint64 {
	sum := make([]uint64, len(a))
	var c uint64
	for i := range a {
		sum[i], c = bits.Add64(a[i], b[i], c)
	}
	return r.reduce(sum, c)
}

func (r residues) sub(a, b []uint64) []uint64 {
	d, borrow := subLimbs(a, b)
	if borrow == 0 {
		return d
	}
	var c uint64
	for i := range d {
		d[i], c = bits.Add64(d[i], r.mod[i], c)
	}
	return d
}

// reduce subtracts the modulus from a + high*2^(64n) once if it is not
// smaller.
func (r residues) reduce(a []uint64, high uint64) []uint64 {
	if d, borrow := subLimbs(a, r.mod); high >= borrow {
		return d
	}
	return a
}

func subLimbs(a, b []uint64) (d []uint64, borrow uint64) {
	d = make([]uint64, len(a))
	for i := range a {
		d[i], borrow = bits.Sub64(a[i], b[i], borrow)
	}
	return d, borrow
}

// bigmodNat is a view of the limbs of a bigmod.Nat.
type bigmodNat struct {
	st    *runtime.Struct
	limbs []runtime.Value
}

func natOf(v runtime.Value) (bigmodNat, error) {
	st := runtime.StructOf(v)
	if st == nil || len(st.Fields) != 1 {
		return bigmodNat{}, fmt.Errorf("bigmod: want a *Nat, got %T", v)
	}
	return bigmodNat{st, wordElems(st.Fields[0])}, nil
}

func (n bigmodNat) words() []uint64 {
	w := make([]uint64, len(n.limbs))
	for i, l := range n.limbs {
		w[i] = wordOf(l)
	}
	return w
}

func (n bigmodNat) store(w []uint64) {
	for i, x := range w {
		n.limbs[i] = int64(x)
	}
}

// resize is Nat.reset, except that it leaves the limbs as they are.
func (n *bigmodNat) resize(size int) error {
	s, ok := runtime.Unwrap(n.st.Fields[0]).(*runtime.Slice)
	if !ok || s.Cap() < int64(size) {
		var typ *runtime.TypeDef
		if ok {
			typ = s.Typ
		}
		s = runtime.NewSlice(make([]runtime.Value, size), typ)
	} else {
		s = s.Reslice(0, int64(size), s.Cap(), s.Typ, true)
	}
	n.st.Fields[0], n.limbs = s, s.Elems()
	if len(n.limbs) != size {
		return fmt.Errorf("bigmod: resized to %d limbs, want %d", len(n.limbs), size)
	}
	return nil
}

func modulusOf(v runtime.Value) (r residues, err error) {
	st := runtime.StructOf(v)
	if st == nil || len(st.Fields) != 4 {
		return r, fmt.Errorf("bigmod: want a *Modulus, got %T", v)
	}
	nat, err := natOf(st.Fields[0])
	if err != nil {
		return r, err
	}
	return residues{nat.words(), wordOf(st.Fields[2])}, nil
}

// natMontgomeryMul is bigmod's x.montgomeryMul(a, b, m).
func natMontgomeryMul(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	var nats [3]bigmodNat
	for i := range nats {
		var err error
		if nats[i], err = natOf(args[i]); err != nil {
			return nil, err
		}
	}
	m, err := modulusOf(args[3])
	if err != nil {
		return nil, err
	}
	x, a, b := nats[0], nats[1].words(), nats[2].words()
	if len(a) < len(m.mod) || len(b) < len(m.mod) {
		return nil, fmt.Errorf("bigmod: montgomeryMul of %d and %d limbs modulo %d", len(a), len(b), len(m.mod))
	}
	if err := x.resize(len(m.mod)); err != nil {
		return nil, err
	}
	x.store(m.mul(a[:len(m.mod)], b[:len(m.mod)]))
	return args[0], nil
}

// natShiftIn is bigmod's x.shiftIn(y, m): x = x * 2^64 + y mod m.
func natShiftIn(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	x, err := natOf(args[0])
	if err != nil {
		return nil, err
	}
	m, err := modulusOf(args[2])
	if err != nil {
		return nil, err
	}
	w, y := x.words(), wordOf(args[1])
	if len(w) != len(m.mod) {
		return nil, fmt.Errorf("bigmod: shiftIn of %d limbs modulo %d", len(w), len(m.mod))
	}
	for i := 63; i >= 0; i-- {
		carry := y >> i & 1
		for j := range w {
			w[j], carry = bits.Add64(w[j], w[j], carry)
		}
		w = m.reduce(w, carry)
	}
	x.store(w)
	return args[0], nil
}

// natAssign is bigmod's x.assign(on, y): x = y if on is 1.
func natAssign(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	x, y, err := natPair(args[0], args[2])
	if err == nil && wordOf(args[1]) == 1 {
		copy(x.limbs, y.limbs)
	}
	return args[0], err
}

// natAdd is bigmod's x.add(y), x += y, and natSub is x.sub(y). They return
// the carry.
func natAdd(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	return natCarry(args, bits.Add64)
}

func natSub(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	return natCarry(args, bits.Sub64)
}

func natCarry(args []runtime.Value, op func(x, y, c uint64) (uint64, uint64)) (runtime.Value, error) {
	x, y, err := natPair(args[0], args[1])
	if err != nil {
		return nil, err
	}
	var w, c uint64
	for i := range x.limbs {
		w, c = op(wordOf(x.limbs[i]), wordOf(y.limbs[i]), c)
		x.limbs[i] = int64(w)
	}
	return int64(c), nil
}

// natPair returns two Nats of the same length.
func natPair(a, b runtime.Value) (x, y bigmodNat, err error) {
	if x, err = natOf(a); err != nil {
		return x, y, err
	}
	if y, err = natOf(b); err != nil {
		return x, y, err
	}
	if len(y.limbs) < len(x.limbs) {
		return x, y, fmt.Errorf("bigmod: %d limbs with %d", len(x.limbs), len(y.limbs))
	}
	return x, y, nil
}
