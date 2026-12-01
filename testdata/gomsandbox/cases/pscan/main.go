package main

import (
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "-selftest" {
		fmt.Fprintln(os.Stderr, "usage: pscan -selftest")
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	ports := []int{port, port + 1}
	type hit struct {
		port int
		open bool
	}
	ch := make(chan hit, len(ports))
	var wg sync.WaitGroup
	for _, p := range ports {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			c, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), 100*time.Millisecond)
			ch <- hit{p, e == nil}
			if c != nil {
				c.Close()
			}
		}(p)
	}
	wg.Wait()
	close(ch)
	m := map[int]bool{}
	for h := range ch {
		m[h.port] = h.open
	}
	for _, p := range ports {
		fmt.Printf("%d open=%v\n", p-port, m[p])
	}
}
