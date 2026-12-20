package runtime

// CloneBytes copies a byte backing while preserving the nil/empty
// distinction and capping the clone at its length.
func CloneBytes(x []byte) []byte {
	if x == nil {
		return nil
	}
	// A fresh exact-length allocation deliberately avoids x[:0:0]: cloning
	// a zero-length subslice through that form keeps the original backing
	// array live through the shared data pointer (go.dev/issue/68488).
	return append(make([]byte, 0, len(x)), x...)
}

// CloneBytesFull copies a byte backing including spare capacity, so the
// clone's len and cap both match the source header.
func CloneBytesFull(x []byte) []byte {
	if x == nil {
		return nil
	}
	full := make([]byte, cap(x))
	copy(full, x[:cap(x)])
	return full[:len(x)]
}
