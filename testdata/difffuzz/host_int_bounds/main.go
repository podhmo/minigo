package main

import (
	"fmt"
	"reflect"
	"time"
)

func main() {
	_, m, _ := time.Date(1997, 9, 2, 0, 0, 0, 0, time.UTC).Date()
	k := reflect.TypeOf(0).Kind()
	s := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
	str := "0123456789abc"
	arr := [12]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	fmt.Println(s[m-1:m+1], s[m:], s[:m], s[k:k+1], str[m-1:m+1], str[m:], arr[m-1:m+1], s[m], str[m], arr[m], s[1:m:m], arr[:k])
	x := make([]int, m, m+1)
	fmt.Println(len(x), cap(x))
	for i := range m {
		fmt.Print(i, " ")
	}
	fmt.Println()
	mp := map[time.Month]int{m: 1}
	fmt.Println(mp[m], mp[time.September])
	s[m] = 100
	s[m]++
	fmt.Println(s)
	d := time.Duration(3)
	fmt.Println(s[d:d+1], s[d], str[:d], 1<<d, 1<<m, m<<1, m>>1, m&3, ^m, -m, m|16, m%4, m&^1)
	m++
	m += 1
	m <<= 1
	fmt.Println(int(m))
	func() { defer func() { fmt.Println(recover()) }(); _ = s[m:] }()
	func() { defer func() { fmt.Println(recover()) }(); _ = s[m] }()
	func() { defer func() { fmt.Println(recover()) }(); m = -1; _ = s[:m] }()
	clear(s[m+1 : m+3])
	copy(s[m+2:], s[k:])
	fmt.Println(s)
	switch {
	case m+2 == 1:
		fmt.Println("one")
	}
}

type MI int

func init() {
	for i := range MI(2) {
		fmt.Printf("%T ", i)
	}
	for i := range time.Duration(2) {
		fmt.Printf("%T ", i)
	}
	for i := range reflect.Kind(2) {
		fmt.Printf("%T ", i)
	}
	for i := range uint8(2) {
		fmt.Printf("%T ", i)
	}
	s := []int{1, 2, 3}
	fmt.Println(s[1.0:2.0], s[:'\x02'])
	m := time.Month(-1)
	func() { defer func() { fmt.Println(recover()) }(); fmt.Println(1 << m) }()
	type W struct{ m time.Month }
	w := W{time.March}
	fmt.Println(s[:w.m], fmt.Sprint(w.m<<w.m))
	w.m <<= 2
	w.m |= 1
	w.m >>= 1
	fmt.Println(int(w.m))
	var u8 = reflect.Kind(200)
	fmt.Println(u8<<3, u8<<62, time.Month(1)<<62, time.Month(-8)>>70)
	a := [4]int{}
	a[w.m-5]++
	pm := &w.m
	*pm -= 5
	a[*pm] += 4
	fmt.Println(a, a[*pm:], len(a[*pm:]))
}
