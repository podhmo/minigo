package main

import (
	"compress/flate"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"strings"
)

// The error types of bound packages that are defined over a basic type have
// methods, and an error that a call returned is one of them.
func main() {
	_, err := base64.StdEncoding.DecodeString("a$b=")
	c, ok := err.(base64.CorruptInputError)
	fmt.Println(c, int64(c), ok)
	var target base64.CorruptInputError
	fmt.Println(errors.As(fmt.Errorf("wrapped: %w", err), &target), int64(target))
	fmt.Println(err == base64.CorruptInputError(1), err == base64.CorruptInputError(2), base64.CorruptInputError(1) == err)
	fmt.Println(errors.Is(err, base64.CorruptInputError(1)))
	switch err {
	case base64.CorruptInputError(1):
		fmt.Println("value")
	default:
		fmt.Println("other value")
	}
	switch err.(type) {
	case base64.CorruptInputError:
		fmt.Println("type")
	default:
		fmt.Println("other type")
	}
	fmt.Println(map[error]int{err: 1}[base64.CorruptInputError(1)])
	fmt.Println(base64.CorruptInputError(3).Error())
	fmt.Printf("%T %d\n", err, err)

	_, err = hex.DecodeString("zz")
	var b hex.InvalidByteError
	fmt.Println(errors.As(err, &b), b, b == 'z')
	fmt.Println(hex.InvalidByteError('q').Error())

	fmt.Println(flate.CorruptInputError(3).Error(), flate.InternalError("x"))

	_, err = png.Decode(strings.NewReader("not a picture"))
	f, ok := err.(png.FormatError)
	fmt.Println(f, ok, string(f))
	fmt.Println(png.UnsupportedError("y").Error())
}
