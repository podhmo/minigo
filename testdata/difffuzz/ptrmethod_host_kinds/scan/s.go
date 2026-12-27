package scan

type Bytes []byte

func (b *Bytes) A(n int) int { return len(*b) }
func (b *Bytes) B(n int) int { c := *b; return len(c) }
func (b *Bytes) C(n int) int { *b = (*b)[n:]; return cap(*b) }
func (b *Bytes) D() (r []int) {
	for i := range *b {
		r = append(r, i)
	}
	for _, x := range *b {
		r = append(r, int(x))
	}
	(*b)[0]++
	return append(r, int((*b)[0]), len(append(*b, 1)), len((*b)[1:]))
}

type S struct{ N int }

func (s *S) E() int { s.N++; t := *s; return t.N + (*s).N }

type M map[string]int

func (m *M) F() (int, int) {
	(*m)["a"]++
	v, ok := (*m)["b"]
	_ = ok
	delete(*m, "a")
	return len(*m), v
}

type I int

func (i *I) G() I { *i++; *i += 2; return *i }

type Arr [3]int

func (a *Arr) H() int {
	a[0] = 4
	n := 0
	for _, x := range a {
		n += x
	}
	return n + len(a) + len(*a) + a[0]
}

type Fn func() int

func (f *Fn) K() int { return (*f)() }

type Str string

func (s *Str) L() string { return string((*s)[0]) + string(*s) + string((*s)[1:]) }
