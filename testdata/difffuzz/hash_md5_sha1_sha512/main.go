package main

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha512"
	"encoding"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"strings"
)

type counter struct {
	h hash.Hash
	n int
}

func (c *counter) Write(p []byte) (int, error) {
	c.n += len(p)
	return c.h.Write(p)
}

func main() {
	data := []byte("The quick brown fox jumps over the lazy dog")
	fmt.Printf("%x\n%x\n", md5.Sum(data), sha1.Sum(data))
	fmt.Printf("%x\n%x\n%x\n%x\n", sha512.Sum512(data), sha512.Sum384(data), sha512.Sum512_224(data), sha512.Sum512_256(data))
	news := []struct {
		name string
		f    func() hash.Hash
	}{
		{"md5", md5.New}, {"sha1", sha1.New}, {"sha512", sha512.New}, {"sha384", sha512.New384},
		{"sha512_224", sha512.New512_224}, {"sha512_256", sha512.New512_256},
	}
	for _, n := range news {
		h := n.f()
		fmt.Println(n.name, h.Size(), h.BlockSize())
		fmt.Printf("%T\n", h)
		io.WriteString(h, "hello ")
		fmt.Fprintf(h, "%s %d", "world", 42)
		w, err := h.Write(data[:3])
		fmt.Println(w, err)
		sum := h.Sum(nil)
		fmt.Println(hex.EncodeToString(sum), len(sum))
		pre := h.Sum([]byte("pre"))
		fmt.Println(string(pre[:3]), bytes.Equal(pre[3:], sum), bytes.Equal(h.Sum(nil), sum))

		st, err := h.(encoding.BinaryMarshaler).MarshalBinary()
		fmt.Println(len(st), err)
		h2 := n.f()
		fmt.Println(h2.(encoding.BinaryUnmarshaler).UnmarshalBinary(st))
		h2.Write(data)
		h.Write(data)
		fmt.Println(bytes.Equal(h.Sum(nil), h2.Sum(nil)))
		fmt.Println(h2.(encoding.BinaryUnmarshaler).UnmarshalBinary([]byte("bad")))
		if c, ok := h.(hash.Cloner); ok {
			c2, err := c.Clone()
			fmt.Println(err, bytes.Equal(c2.Sum(nil), h.Sum(nil)))
		}
		h.Reset()
		fmt.Printf("%x\n", h.Sum(nil))

		m := hmac.New(n.f, []byte("key"))
		m.Write(data)
		tag := m.Sum(nil)
		fmt.Printf("%x %v\n", tag, hmac.Equal(tag, tag[:]))

		c := &counter{h: n.f()}
		k, err := io.Copy(c, strings.NewReader(strings.Repeat("0123456789", 1000)))
		fmt.Println(k, err, c.n, base64.StdEncoding.EncodeToString(c.h.Sum(nil)))
	}
	a := md5.Sum([]byte("a"))
	b := md5.Sum([]byte("a"))
	fmt.Println(a == b, len(a), hex.EncodeToString(a[:]))
	fmt.Printf("%T %T %T\n", a, sha1.Sum(nil), sha512.Sum512(nil))
	seen := map[[md5.Size]byte]int{a: 1}
	seen[b]++
	fmt.Println(seen[a], len(seen))
	var buf [sha1.Size]byte
	s := sha1.New()
	copy(buf[:], s.Sum(nil))
	fmt.Println(buf == sha1.Sum(nil))
	mw := io.MultiWriter(s, md5.New())
	mw.Write(data)
	fmt.Printf("%x\n", s.Sum(nil))
	for _, c := range []crypto.Hash{crypto.MD5, crypto.SHA1, crypto.SHA384, crypto.SHA512, crypto.SHA512_224, crypto.SHA512_256} {
		fmt.Println(c, c.Available(), c.Size())
		h := c.New()
		h.Write(data)
		fmt.Printf("%x\n", h.Sum(nil))
	}
	const total = md5.Size + sha1.Size + sha512.Size + sha512.Size224 + sha512.BlockSize
	var arr [total]int
	fmt.Println(len(arr), md5.BlockSize, sha1.BlockSize, sha512.Size384, sha512.Size256)
}
