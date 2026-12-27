package stdlib

import (
	"fmt"
	"math/bits"

	"github.com/podhmo/minigo/internal/runtime"
)

// chacha8Block fills *buf with the four interleaved ChaCha8 blocks from
// counter on. It is internal/chacha8rand.block, which gc has in assembly.
func chacha8Block(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	var seed, buf *runtime.Slice
	if len(args) == 3 {
		seed, buf = arrayBehind(args[0]), arrayBehind(args[1])
	}
	if seed == nil || seed.Len() != 4 || buf == nil || buf.Len() != 32 {
		return nil, fmt.Errorf("chacha8rand.block: want *[4]uint64, *[32]uint64 and a counter, got %v", args)
	}
	counter := uint32(wordOf(args[2]))
	key := [8]uint32{}
	for i := range key {
		key[i] = uint32(uint64(wordOf(seed.Elem(int64(i/2)))) >> (i % 2 * 32))
	}
	var out [32]uint64
	for block := range 4 {
		x := [16]uint32{0x61707865, 0x3320646e, 0x79622d32, 0x6b206574}
		copy(x[4:], key[:])
		x[12] = counter + uint32(block)
		quarter := func(a, b, c, d int) {
			x[a] += x[b]
			x[d] = bits.RotateLeft32(x[d]^x[a], 16)
			x[c] += x[d]
			x[b] = bits.RotateLeft32(x[b]^x[c], 12)
			x[a] += x[b]
			x[d] = bits.RotateLeft32(x[d]^x[a], 8)
			x[c] += x[d]
			x[b] = bits.RotateLeft32(x[b]^x[c], 7)
		}
		for range 4 {
			for i := range 4 {
				quarter(i, 4+i, 8+i, 12+i)
			}
			for i := range 4 {
				quarter(i, 4+(i+1)%4, 8+(i+2)%4, 12+(i+3)%4)
			}
		}
		// unlike ChaCha20, only the key is added back
		for i, k := range key {
			x[4+i] += k
		}
		for i, w := range x {
			out[2*i+block/2] |= uint64(w) << (block % 2 * 32)
		}
	}
	for i, w := range out {
		buf.SetElem(int64(i), int64(w))
	}
	return runtime.NIL, nil
}

// arrayBehind returns the array p points to, or nil.
func arrayBehind(p runtime.Value) *runtime.Slice {
	v, ok := runtime.DerefValue(p)
	if !ok {
		return nil
	}
	s, _ := runtime.Unwrap(v).(*runtime.Slice)
	return s
}
