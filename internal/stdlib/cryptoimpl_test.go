package stdlib

import (
	"bytes"
	"crypto/elliptic"
	"crypto/rand"
	"math/big"
	"slices"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func TestSysrandIgnoresReplacedReader(t *testing.T) {
	orig := rand.Reader
	rand.Reader = bytes.NewReader(nil) // crypto/rand.Read would end the process
	defer func() { rand.Reader = orig }()

	s := runtime.NewByteSlice(make([]byte, 32), nil)
	if _, err := sysrandRead(nil, []runtime.Value{s}); err != nil {
		t.Fatal(err)
	}
	if b, ok := s.Bytes(); !ok || bytes.Equal(b, make([]byte, 32)) {
		t.Errorf("read %x, want random bytes", b)
	}
}

// The field functions agree with math/big, at the edges of the range and on
// random elements.
func TestFiatFields(t *testing.T) {
	for name, curve := range map[string]elliptic.Curve{
		"p224": elliptic.P224(), "p256": elliptic.P256(), "p384": elliptic.P384(), "p521": elliptic.P521(),
	} {
		t.Run(name, func(t *testing.T) { testFiatField(t, fiatFields[name], curve.Params().P) })
	}
}

func testFiatField(t *testing.T, f residues, p *big.Int) {
	n := len(f.mod)
	toInt := func(a []uint64) *big.Int {
		n := new(big.Int)
		for _, w := range slices.Backward(a) {
			n.Lsh(n, 64).Or(n, new(big.Int).SetUint64(w))
		}
		return n
	}
	toLimbs := func(x *big.Int) []uint64 {
		x = new(big.Int).Set(x)
		a := make([]uint64, n)
		for i := range a {
			a[i] = x.Uint64()
			x.Rsh(x, 64)
		}
		return a
	}
	if got := toInt(f.mod); got.Cmp(p) != 0 {
		t.Fatalf("prime = %x, want %x", got, p)
	}
	rInv := new(big.Int).ModInverse(new(big.Int).Lsh(big.NewInt(1), uint(64*n)), p)
	elems := []*big.Int{big.NewInt(0), big.NewInt(1), new(big.Int).Sub(p, big.NewInt(1))}
	for range 40 {
		x, err := rand.Int(rand.Reader, p)
		if err != nil {
			t.Fatal(err)
		}
		elems = append(elems, x)
	}
	for _, x := range elems {
		for _, y := range elems {
			mul := new(big.Int).Mul(x, y)
			for _, tt := range []struct {
				name string
				got  []uint64
				want *big.Int
			}{
				{"mul", f.mul(toLimbs(x), toLimbs(y)), mul.Mul(mul, rInv)},
				{"add", f.add(toLimbs(x), toLimbs(y)), new(big.Int).Add(x, y)},
				{"sub", f.sub(toLimbs(x), toLimbs(y)), new(big.Int).Sub(x, y)},
			} {
				if want := tt.want.Mod(tt.want, p); toInt(tt.got).Cmp(want) != 0 {
					t.Fatalf("%s(%x, %x) = %x, want %x", tt.name, x, y, toInt(tt.got), want)
				}
			}
		}
	}
}
