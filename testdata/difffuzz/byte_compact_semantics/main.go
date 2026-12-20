package main

import (
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"slices"
	"sort"
)

type namedBytes []byte

func main() {
	b := []byte("abcdef")
	sub := b[1:4]
	p := &sub[0]
	*p = 'Z'
	clipped := sub[:2:2]
	clipped = append(clipped, 'Q')
	fmt.Println("alias", string(b), string(sub), string(clipped), len(clipped), cap(clipped))

	full := b[1:4:4]
	full = append(full, 'R')
	fmt.Println("full", string(b), string(full), len(full), cap(full))

	base := []byte("abcdd")
	ins := slices.Insert(slices.Clone(base), 1, 'X')
	del := slices.Delete(slices.Clone(base), 1, 3)
	grown := slices.Grow([]byte("ab"), 8)
	clip := slices.Clip(grown[:2])
	fmt.Println("slices", string(ins), string(del), len(grown), cap(grown), len(clip), cap(clip))

	nb := namedBytes("abcd")
	nb[1] = 'Z'
	nip := net.IP([]byte{1, 2, 3, 4})
	nip[1] = 9
	jb, err := json.Marshal([]byte("hello"))
	fmt.Println("named", string(nb), nip.String(), string(jb), err == nil)

	fmt.Println("deepequal", reflect.DeepEqual([]byte("same"), []byte("same")), reflect.DeepEqual([]byte("same"), []byte("diff")))

	sb := []byte("dcba")
	sort.Slice(sb, func(i, j int) bool { return sb[i] < sb[j] })
	st := []byte("dcba")
	sort.SliceStable(st, func(i, j int) bool { return st[i] < st[j] })
	fmt.Println("sort", string(sb), string(st))

	var nilb []byte
	nilb = append(nilb)
	one := append(nilb, 'x')
	ov := []byte("memmove")
	copy(ov[2:], ov[1:5])
	spread := append([]byte("ab"), []byte("cd")...)
	sum := 0
	for _, c := range spread {
		sum += int(c)
	}
	var anyb any = []byte("id")
	asserted, assertOK := anyb.([]byte)
	cl := []byte("clearx")
	clear(cl[1:3])
	fmt.Println("core", nilb == nil, string(one), string(ov), string(spread), sum, string(asserted), assertOK)
	fmt.Printf("clear %q\n", string(cl))

	arr := [4]byte{'a', 'b', 'c', 'd'}
	as := arr[:]
	ep := &as[1]
	*ep = 'Z'
	ap := (*[4]byte)(as)
	ap[2] = 'Y'
	fmt.Println("ptrs", string(as), string(arr[:]), ep == &as[1])
}
