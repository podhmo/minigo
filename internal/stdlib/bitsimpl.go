package stdlib

import (
	"fmt"
	"math/bits"

	"github.com/podhmo/minigo/internal/runtime"
)

// The functions of math/bits that the gc compiler turns into one or a few
// instructions. Their Go bodies give the same results, but they are the inner
// loops of hashes, ciphers and big numbers. Div and Rem keep their bodies,
// which panic for some operands.
var bitsFuncs = map[string]bitsFunc{
	"Add":   {bits.Add, addWords(64)},
	"Add32": {bits.Add32, addWords(32)},
	"Add64": {bits.Add64, addWords(64)},

	"Sub":   {bits.Sub, subWords(64)},
	"Sub32": {bits.Sub32, subWords(32)},
	"Sub64": {bits.Sub64, subWords(64)},

	"Mul":   {bits.Mul, mulWords(64)},
	"Mul32": {bits.Mul32, mulWords(32)},
	"Mul64": {bits.Mul64, mulWords(64)},

	"Len":   {bits.Len, lenWord(64)},
	"Len8":  {bits.Len8, lenWord(8)},
	"Len16": {bits.Len16, lenWord(16)},
	"Len32": {bits.Len32, lenWord(32)},
	"Len64": {bits.Len64, lenWord(64)},

	"TrailingZeros":   {bits.TrailingZeros, trailingZeros(64)},
	"TrailingZeros8":  {bits.TrailingZeros8, trailingZeros(8)},
	"TrailingZeros16": {bits.TrailingZeros16, trailingZeros(16)},
	"TrailingZeros32": {bits.TrailingZeros32, trailingZeros(32)},
	"TrailingZeros64": {bits.TrailingZeros64, trailingZeros(64)},

	"OnesCount":   {bits.OnesCount, onesCount(64)},
	"OnesCount8":  {bits.OnesCount8, onesCount(8)},
	"OnesCount16": {bits.OnesCount16, onesCount(16)},
	"OnesCount32": {bits.OnesCount32, onesCount(32)},
	"OnesCount64": {bits.OnesCount64, onesCount(64)},

	"RotateLeft":   {bits.RotateLeft, rotateLeft(64)},
	"RotateLeft8":  {bits.RotateLeft8, rotateLeft(8)},
	"RotateLeft16": {bits.RotateLeft16, rotateLeft(16)},
	"RotateLeft32": {bits.RotateLeft32, rotateLeft(32)},
	"RotateLeft64": {bits.RotateLeft64, rotateLeft(64)},
}

func init() {
	for name, f := range bitsFuncs {
		intrinsicImpls["math/bits."+name] = f.builtin(name)
	}
}

// bitsFunc is a function of math/bits.
type bitsFunc struct {
	target any    // the function itself, for its type
	fn     wordOp // the same over runtime values
}

// wordOp computes a result from up to 3 words of at most 64 bits.
type wordOp func(x [3]uint64) runtime.Value

func (f bitsFunc) builtin(name string) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		var x [3]uint64
		if len(args) > len(x) {
			return nil, fmt.Errorf("bits.%s: got %d arguments", name, len(args))
		}
		for i, a := range args {
			x[i] = wordOf(a)
		}
		return f.fn(x), nil
	}
}

func wordPair(a, b uint64) runtime.Value {
	return &runtime.Tuple{Elems: []runtime.Value{int64(a), int64(b)}}
}

// lowBits returns the size lowest bits of x.
func lowBits(x uint64, size int) uint64 { return x << (64 - size) >> (64 - size) }

func addWords(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		if size == 64 {
			return wordPair(bits.Add64(x[0], x[1], x[2]))
		}
		sum := lowBits(x[0], size) + lowBits(x[1], size) + x[2]
		return wordPair(lowBits(sum, size), sum>>size)
	}
}

func subWords(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		diff, borrow := bits.Sub64(lowBits(x[0], size), lowBits(x[1], size), x[2])
		return wordPair(lowBits(diff, size), borrow)
	}
}

func mulWords(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		if size == 64 {
			return wordPair(bits.Mul64(x[0], x[1]))
		}
		p := lowBits(x[0], size) * lowBits(x[1], size)
		return wordPair(p>>size, lowBits(p, size))
	}
}

func lenWord(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		return int64(bits.Len64(lowBits(x[0], size)))
	}
}

func trailingZeros(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		return int64(min(bits.TrailingZeros64(lowBits(x[0], size)), size))
	}
}

func onesCount(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		return int64(bits.OnesCount64(lowBits(x[0], size)))
	}
}

func rotateLeft(size int) wordOp {
	return func(x [3]uint64) runtime.Value {
		k := int(x[1]) & (size - 1)
		w := lowBits(x[0], size)
		return int64(lowBits(w<<k|w>>(size-k), size))
	}
}
