package byteshadow

func AppendShiftWidth(n uint) int {
	type byte = uint16
	var xs []byte
	xs = append(xs, 1<<n>>8)
	return int(xs[0])
}
