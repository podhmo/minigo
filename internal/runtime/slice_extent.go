package runtime

// Len reports the slice's length: N for a [Slice.Virtual] slice,
// len(Elems) otherwise.
func (s *Slice) Len() int64 { return s.measure(true) }

// Cap reports the slice's capacity: CapN for a [Slice.Virtual] slice,
// cap(Elems) otherwise.
func (s *Slice) Cap() int64 { return s.measure(false) }

func (s *Slice) measure(length bool) int64 {
	if s.Virtual() {
		if length {
			return s.virtual.N
		}
		return s.virtual.CapN
	}
	if s.byteCompact {
		if length {
			return int64(len(s.bytes))
		}
		return int64(cap(s.bytes))
	}
	if length {
		return int64(len(s.elems))
	}
	return int64(cap(s.elems))
}

// AppendByteSlice appends byte backing using growslice's capacity rule.
// Within capacity the returned backing aliases old, like Go append.
func AppendByteSlice(old, add []byte, typ *TypeDef, hadSpread bool) *Slice {
	newLen := len(old) + len(add)
	var out []byte
	if newLen > cap(old) {
		tc := GrowSliceCap(newLen, len(old), cap(old), 1, true, hadSpread)
		out = make([]byte, newLen, tc)
		copy(out, old)
		copy(out[len(old):], add)
	} else {
		out = append(old, add...)
	}
	return NewByteSlice(out, typ)
}
