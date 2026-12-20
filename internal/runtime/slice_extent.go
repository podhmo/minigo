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
			return s.N
		}
		return s.CapN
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
