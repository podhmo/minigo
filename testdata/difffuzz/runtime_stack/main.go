package main

import (
	"fmt"
	"net"
	"runtime"
	"runtime/debug"
	"strings"
)

func where() []byte {
	buf := make([]byte, 4096)
	return buf[:runtime.Stack(buf, false)]
}

func main() {
	s := string(where())
	fmt.Println(strings.HasPrefix(s, "goroutine "), strings.Contains(s, "[running]:\n"))
	fmt.Println(strings.Contains(s, "main.where("), strings.Contains(s, "main.main("), strings.Contains(s, "main.go:"))
	fmt.Println(runtime.Stack(nil, false), runtime.Stack(make([]byte, 9), false))
	d := string(debug.Stack())
	fmt.Println(strings.Contains(d, "main.main("), strings.HasSuffix(d, "\n"))
	ip := net.ParseIP("192.0.2.1")
	fmt.Println(runtime.Stack(ip, false), string(ip[:10]))
}
