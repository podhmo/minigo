package stdlib

import "github.com/podhmo/minigo/internal/runtime"

// directCall returns a caller for fn when it has one of the signatures of
// the small functions that loops call (bytes.Equal, strings.HasPrefix,
// unicode.IsLetter), and nil otherwise. For those the reflect call costs
// more than the function itself. ok is false when an argument needs the
// conversions of the general path.
func directCall(fn any) func(args []runtime.Value) (res any, ok bool) {
	switch fn := fn.(type) {
	case func([]byte, []byte) bool:
		return direct2(fn, bytesArg, bytesArg)
	case func([]byte, []byte) int:
		return direct2(fn, bytesArg, bytesArg)
	case func([]byte, byte) int:
		return direct2(fn, bytesArg, byteArg)
	case func(string, string) bool:
		return direct2(fn, stringArg, stringArg)
	case func(string, string) int:
		return direct2(fn, stringArg, stringArg)
	case func(string, string) string:
		return direct2(fn, stringArg, stringArg)
	case func(string, byte) int:
		return direct2(fn, stringArg, byteArg)
	case func(string, rune) int:
		return direct2(fn, stringArg, runeArg)
	case func(string, rune) bool:
		return direct2(fn, stringArg, runeArg)
	case func(string) string:
		return direct1(fn, stringArg)
	case func(string) int:
		return direct1(fn, stringArg)
	case func(rune) bool:
		return direct1(fn, runeArg)
	case func(rune) rune:
		return direct1(fn, runeArg)
	case func(rune) int:
		return direct1(fn, runeArg)
	case func([]byte) int:
		return direct1(fn, bytesArg)
	}
	return nil
}

func direct1[A, R any](fn func(A) R, arg func(runtime.Value) (A, bool)) func([]runtime.Value) (any, bool) {
	return func(args []runtime.Value) (any, bool) {
		if len(args) != 1 {
			return nil, false
		}
		a, ok := arg(args[0])
		if !ok {
			return nil, false
		}
		return fn(a), true
	}
}

func direct2[A, B, R any](fn func(A, B) R, argA func(runtime.Value) (A, bool), argB func(runtime.Value) (B, bool)) func([]runtime.Value) (any, bool) {
	return func(args []runtime.Value) (any, bool) {
		if len(args) != 2 {
			return nil, false
		}
		a, ok := argA(args[0])
		if !ok {
			return nil, false
		}
		b, ok := argB(args[1])
		if !ok {
			return nil, false
		}
		return fn(a, b), true
	}
}

func bytesArg(v runtime.Value) ([]byte, bool) {
	sv, ok := runtime.Unwrap(v).(*runtime.Slice)
	if !ok {
		return nil, false
	}
	return sv.Bytes()
}

func stringArg(v runtime.Value) (string, bool) {
	s, ok := runtime.Unwrap(v).(string)
	return s, ok
}

func byteArg(v runtime.Value) (byte, bool) {
	n, ok := runtime.Unwrap(v).(int64)
	return byte(n), ok
}

func runeArg(v runtime.Value) (rune, bool) {
	n, ok := runtime.Unwrap(v).(int64)
	return rune(n), ok
}
