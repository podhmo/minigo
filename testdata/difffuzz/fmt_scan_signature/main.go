package main

import "fmt"

type T int

func (t *T) Scan(x int, verb int) error { *t = 99; return nil }

type U int

func (t *U) Scan(s fmt.ScanState, verb int32) error { *t = 98; return nil }

type W int

func (t *W) Scan(s fmt.ScanState, verb rune) string { *t = 97; return "" }

type SS = fmt.ScanState
type X int

func (t *X) Scan(s SS, verb rune) (err error) { *t = 96; return }

type MyState interface{ fmt.ScanState }
type Y int

func (t *Y) Scan(s MyState, verb rune) error { *t = 95; return nil }

type Z int

func (t *Z) Scan(s any) error { *t = 94; return nil }

type Emb struct{ X }

func main() {
	var t T
	n, err := fmt.Sscan("42", &t)
	fmt.Printf("n=%d err=%v t=%d\n", n, err, t)
	var u U
	n, err = fmt.Sscan("42", &u)
	fmt.Println(n, err, u)
	var w W
	n, err = fmt.Sscan("42", &w)
	fmt.Println(n, err, w)
	var x X
	n, err = fmt.Sscanf("42", "%d", &x)
	fmt.Println(n, err, x)
	var y Y
	n, err = fmt.Sscan("42", &y)
	fmt.Println(n, err, y)
	var z Z
	n, err = fmt.Sscan("42", &z)
	fmt.Println(n, err, z)
	var e Emb
	n, err = fmt.Sscan("42", &e)
	fmt.Println(n, err, e.X)
	_, ok := any(&t).(fmt.Scanner)
	_, ok2 := any(&u).(fmt.Scanner)
	fmt.Println(ok, ok2)
}
