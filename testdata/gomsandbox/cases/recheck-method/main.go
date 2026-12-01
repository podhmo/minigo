package main

import "fmt"

type server struct{ prefix string }

func (s server) ServeHTTP(w fmt.State, r string) {}
func (s server) String() string                  { return s.prefix + "!" }
func main()                                      { fmt.Println(server{"go"}.String()) }
