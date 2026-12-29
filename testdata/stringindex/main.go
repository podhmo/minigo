package stringindex

import (
	"fmt"
	"reflect"
)

func AssignBothSpellings() int {
	s := "az"
	var b byte = s[0]
	var u uint8 = s[1]
	return int(b) + int(u) // 97 + 122 = 219
}

func AssertBothSpellings() int {
	var x any = "a"[0]
	if _, ok := x.(byte); !ok {
		return -1
	}
	if _, ok := x.(uint8); !ok {
		return -2
	}
	return 1
}

func TypeSwitchByte() int {
	switch v := any("a"[0]).(type) {
	case byte:
		return int(v)
	default:
		return -1
	}
}

func TypeSwitchUint8() int {
	switch v := any("a"[0]).(type) {
	case uint8:
		return int(v)
	default:
		return -1
	}
}

func FormatByte() string {
	return fmt.Sprintf("%T/%v", "a"[0], "a"[0])
}

func ReflectByte() string {
	t := reflect.TypeOf("a"[0])
	return fmt.Sprintf("%s/%s/%v", t.String(), t.Kind(), t == reflect.TypeOf(uint8(0)))
}

func IndependentSharedReads() int {
	a, b := "a"[0], "a"[0]
	a++
	return int(a) + int(b)
}
