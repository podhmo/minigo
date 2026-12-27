// The trace httptrace.WithClientTrace stores is found through WithCancel.
package main

import (
	"context"
	"fmt"
	"net/http/httptrace"
)

func main() {
	var a, b, c bool
	t := &httptrace.ClientTrace{
		WroteHeaders: func() { a = true },
		GetConn:      func(hostPort string) { b = true },
		GotConn:      func(httptrace.GotConnInfo) { c = true },
	}
	ctx := httptrace.WithClientTrace(context.Background(), t)
	x := httptrace.ContextClientTrace(ctx)
	fmt.Println(x == t, x != nil && x.GetConn != nil)
	x.GetConn("x")
	x.WroteHeaders()
	x.GotConn(httptrace.GotConnInfo{})
	fmt.Println(a, b, c)
	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	fmt.Println(httptrace.ContextClientTrace(ctx2) == t)
}
