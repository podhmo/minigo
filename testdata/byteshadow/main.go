package byteshadow

import "net"

func AppendShiftWidth(n uint) int {
	type byte = uint16
	var xs []byte
	xs = append(xs, 1<<n>>8)
	return int(xs[0])
}

func NetIPShares() string {
	type byte = uint8
	var xs []byte
	xs = append(xs, 1, 2, 3, 4)
	ip := net.IP(xs)
	xs[0] = 9
	return ip.String()
}

func PointerAlias() int {
	type byte = *uint8
	var xs []byte
	x := uint8(7)
	xs = append(xs, &x)
	return int(*xs[0])
}
