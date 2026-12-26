// Package constraintshadow declares its own byte and rune, which a
// constraint must not take for uint8 and int32. The Go compiler rejects
// both functions.
package constraintshadow

type byte uint8

type rune = string

func exact[T uint8](x T) T { return x }

func near[T ~rune](x T) T { return x }

func ByteBad() int { return int(exact[byte](1)) }

func RuneBad() int { return int(near(int32(1))) }
