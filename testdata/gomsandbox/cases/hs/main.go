package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "-selftest" {
		fmt.Fprintln(os.Stderr, "usage: hs -selftest")
		os.Exit(2)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
		} else {
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()
	urls := []string{srv.URL + "/", srv.URL + "/missing"}
	type result struct {
		path   string
		status int
	}
	ch := make(chan result, len(urls))
	var wg sync.WaitGroup
	for _, u := range urls {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			res, err := http.Head(u)
			if err != nil {
				ch <- result{u, 0}
				return
			}
			res.Body.Close()
			ch <- result{u, res.StatusCode}
		}(u)
	}
	wg.Wait()
	close(ch)
	got := map[string]int{}
	for r := range ch {
		got[r.path] = r.status
	}
	for _, u := range urls {
		fmt.Printf("%s %d\n", u[len(srv.URL):], got[u])
	}
}
