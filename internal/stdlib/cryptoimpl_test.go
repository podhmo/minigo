package stdlib

import (
	"bytes"
	"crypto/elliptic"
	"crypto/rand"
	"math/big"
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

// The P-384 field functions agree with math/big, at the edges of the range
// and on random elements.
func TestP384Field(t *testing.T) {
	toInt := func(a p384Limbs) *big.Int {
		n := new(big.Int)
		for i := len(a) - 1; i >= 0; i-- {
			n.Lsh(n, 64).Or(n, new(big.Int).SetUint64(a[i]))
		}
		return n
	}
	toLimbs := func(n *big.Int) (a p384Limbs) {
		n = new(big.Int).Set(n)
		for i := range a {
			a[i] = n.Uint64()
			n.Rsh(n, 64)
		}
		return a
	}
	p := toInt(p384Prime)
	if want := elliptic.P384().Params().P; p.Cmp(want) != 0 {
		t.Fatalf("prime = %x, want %x", p, want)
	}
	rInv := new(big.Int).ModInverse(new(big.Int).Lsh(big.NewInt(1), 384), p)
	elems := []*big.Int{big.NewInt(0), big.NewInt(1), new(big.Int).Sub(p, big.NewInt(1))}
	for range 40 {
		n, err := rand.Int(rand.Reader, p)
		if err != nil {
			t.Fatal(err)
		}
		elems = append(elems, n)
	}
	for _, x := range elems {
		for _, y := range elems {
			mul := new(big.Int).Mul(x, y)
			for _, tt := range []struct {
				name string
				got  p384Limbs
				want *big.Int
			}{
				{"mul", p384Mul(toLimbs(x), toLimbs(y)), mul.Mul(mul, rInv)},
				{"add", p384Add(toLimbs(x), toLimbs(y)), new(big.Int).Add(x, y)},
				{"sub", p384Sub(toLimbs(x), toLimbs(y)), new(big.Int).Sub(x, y)},
			} {
				if want := tt.want.Mod(tt.want, p); toInt(tt.got).Cmp(want) != 0 {
					t.Fatalf("%s(%x, %x) = %x, want %x", tt.name, x, y, toInt(tt.got), want)
				}
			}
		}
	}
}
