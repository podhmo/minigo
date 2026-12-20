package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"slices"
	"sort"
)

type namedBytes []byte
type Code uint8

func (c Code) GoString() string { return "Code!" }
func (c Code) String() string   { return "code" }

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
	var deepNil []byte
	fmt.Println("deepnil", reflect.DeepEqual(deepNil, []byte{}), reflect.DeepEqual(deepNil, deepNil))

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

	emptyClone := slices.Clone([]byte{})
	jempty, emptyErr := json.Marshal(emptyClone)
	var nilBytes []byte
	jnil, nilErr := json.Marshal(slices.Clone(nilBytes))
	fmt.Println("clone", string(jempty), emptyErr == nil, string(jnil), nilErr == nil)

	aseed := make([]byte, 1, 8)
	aseed[0] = 'a'
	aseq := slices.AppendSeq(aseed, slices.Values([]byte{'b'}))
	aseq[0] = 'z'
	fmt.Println("appendseq", string(aseed), string(aseq), len(aseq), cap(aseq))

	mseed := make([]byte, 1, 8)
	mseed[0] = 'a'
	mfull := mseed[:cap(mseed)]
	mb, mc := byte('b'), byte('c')
	mout := slices.AppendSeq(mseed, func(yield func(byte) bool) {
		if !yield(mb) {
			return
		}
		mfull[1] = 'q'
		if !yield(mc) {
			return
		}
		mfull[2] = 'r'
	})
	var nseed []byte
	nout := slices.AppendSeq(nseed, slices.Values([]byte{'x'}))
	fmt.Println("appendseqstream", string(mout), len(mout), cap(mout), cap(nout))

	var useed []byte
	uout := slices.AppendSeq(useed, func(yield func(byte) bool) {
		yield(65)
	})
	fmt.Println("appendseqconst", string(uout), len(uout), cap(uout))

	shiftn := 4
	var shiftseed []byte
	shiftout := slices.AppendSeq(shiftseed, func(yield func(byte) bool) {
		yield((1 << shiftn) / 2)
	})
	fmt.Println("appendseqshift", shiftout[0], cap(shiftout))

	cb := []byte{1, 2}
	idx := slices.IndexFunc(cb, func(x byte) bool {
		if x == 1 {
			cb[1] = 9
		}
		return x == 9
	})
	df := []byte{1, 2, 3}
	dout := slices.DeleteFunc(df, func(x byte) bool {
		if x == 1 {
			df[2] = 9
		}
		return x == 9
	})
	fmt.Printf("callbacks %d %q\n", idx, string(dout))

	zv := make([]struct{}, 1)
	clear(zv)
	fmt.Println("vclear", len(zv), reflect.DeepEqual(make([]struct{}, 4), make([]struct{}, 4)))

	buf := bytes.NewBufferString("ab")
	bp := (*[2]byte)(buf.Bytes())
	acopy := *bp
	acopy[0] = 'z'
	fmt.Println("hostcopy", buf.String(), string(acopy[:]))

	fmt.Printf("gostring %#v\n", slices.Collect(slices.Values([]Code{1})))

	rbase := make([]byte, 1, 8)
	rbase[0] = 'a'
	rdst := reflect.ValueOf(&rbase).Elem()
	rapp := reflect.AppendSlice(rdst, reflect.ValueOf([]byte{'b'})).Interface().([]byte)
	rapp[0] = 'z'
	var rnil []byte
	rout := reflect.AppendSlice(reflect.ValueOf(&rnil).Elem(), reflect.ValueOf([]byte{'x'})).Interface().([]byte)
	fmt.Println("reflectappend", string(rbase), string(rapp), cap(rapp), rout == nil, string(rout), cap(rout))

	var setb []byte
	setv := reflect.ValueOf(&setb).Elem()
	setv.SetBytes([]byte{})
	emptyAfterSet := setb == nil
	setv.SetBytes(nil)
	fmt.Println("setbytes", emptyAfterSet, setb == nil)

	var definedBytes []Code
	reflect.ValueOf(&definedBytes).Elem().SetBytes([]byte{42})
	var anyCode any = definedBytes[0]
	_, codeOK := anyCode.(Code)
	fmt.Printf("setbytesdefined %v %T %v\n", codeOK, definedBytes[0], definedBytes[0])

	{
		type byte string
		var x []byte
		v := reflect.ValueOf(&x).Elem()
		out := reflect.Append(v, reflect.ValueOf(byte("a"))).Interface().([]byte)
		fmt.Println("shadowstring", out[0], len(out))
	}
	{
		type byte uint8
		var x []byte
		v := reflect.ValueOf(&x).Elem()
		out := reflect.Append(v, reflect.ValueOf(byte(7))).Interface().([]byte)
		fmt.Println("shadowuint", out[0], len(out))
	}

	arr := [4]byte{'a', 'b', 'c', 'd'}
	as := arr[:]
	ep := &as[1]
	*ep = 'Z'
	ap := (*[4]byte)(as)
	ap[2] = 'Y'
	fmt.Println("ptrs", string(as), string(arr[:]), ep == &as[1])

	rarray := reflect.ValueOf([]byte{1, 2, 3}).Convert(reflect.TypeOf([3]byte{}))
	fmt.Println("reflectarraycap", rarray.Len(), rarray.Cap())
}
