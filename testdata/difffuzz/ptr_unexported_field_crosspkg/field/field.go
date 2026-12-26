package field

type Element struct{ l0, l1 uint64 }

func (v *Element) Set(a *Element) *Element { *v = *a; return v }
func (v *Element) Add(a, b *Element) *Element {
	v.l0 = a.l0 + b.l0
	return v
}
func New(n uint64) *Element { return &Element{n, n} }
func Load(p *int) int       { return *p }
func Store(p *int)          { *p = 9 }
func Inc(p *int)            { *p++; *p += 2 }
func Swap(p, q *int)        { *p, *q = *q, *p }
