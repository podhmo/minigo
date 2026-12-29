package byteappend

import "fmt"

func MultiOrder() string {
	return string(append([]byte{'a'}, 'b', 'c'))
}

func SpreadOrder() string {
	tail := []byte{'b', 'c'}
	return string(append([]byte{'a'}, tail...))
}

func NilAppend() string {
	var xs []byte
	return string(append(xs, 'x'))
}

func WithinCapacityAliases() string {
	xs := make([]byte, 2, 4)
	xs[0] = 'a'
	xs[1] = 'b'
	before := xs
	after := append(xs, 'c')
	before[0] = 'z'
	return fmt.Sprintf("%d/%s", len(before), after)
}

func GrowthDoesNotAlias() string {
	xs := []byte{'a', 'b'}
	before := xs
	after := append(xs, 'c')
	before[0] = 'z'
	return fmt.Sprintf("%d/%s", len(before), after)
}

type namedBytes []byte

func NamedSliceAppend() string {
	var xs namedBytes
	xs = append(xs, 'a', 'b')
	return fmt.Sprintf("%s/%d", xs, len(xs))
}

func OverlappingSpread() string {
	b := make([]byte, 3, 8)
	copy(b, "abc")
	b = append(b[:1], b...)
	return string(b)
}
