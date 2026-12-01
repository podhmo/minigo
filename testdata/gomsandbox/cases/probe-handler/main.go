package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
)

func handler(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "via HandlerFunc: %s\n", r.URL.Path)
}
func main() {
	mux := http.HandlerFunc(handler)
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		panic(e)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	res, e := http.Get("http://" + ln.Addr().String() + "/x")
	if e != nil {
		panic(e)
	}
	b, e := io.ReadAll(res.Body)
	res.Body.Close()
	if e != nil {
		panic(e)
	}
	fmt.Print(string(b))
	srv.Close()
}
