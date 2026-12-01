package main

import (
	"fmt"
	"net"
	"net/http"
)

func handler(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "via HandlerFunc: %s", r.URL.Path)
}

func main() {
	mux := http.HandlerFunc(handler)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Println("listen error:", err)
		return
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	res, err := http.Get("http://" + ln.Addr().String() + "/x")
	if err != nil {
		fmt.Println("get error:", err)
		return
	}
	defer res.Body.Close()
	buf := make([]byte, 128)
	n, _ := res.Body.Read(buf)
	fmt.Println(string(buf[:n]))
}
