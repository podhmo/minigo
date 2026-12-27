package navigate

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var implFiles = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.26\n",
	"api/api.go": `package api

import (
	"io"
	"example.com/missing"
)

type Bytes = []byte

type Store interface {
	io.Closer
	Get(key string, opts ...int) (Bytes, error)
}

type Hidden interface{ hidden() }

type Getter[K comparable, V any] interface {
	Get(K) V
	Same(K, K) bool
}

type Number interface{ ~int | ~string }

type Any interface{ any }

type Opaque interface{ Do(missing.T) }

type Funcs interface {
	Do(func(x map[string]*io.Reader) (n int), [2]chan<- struct{ A, B int }) interface{ Close() error }
}
`,
	"impl/impl.go": `package impl

import (
	"io"
	"example.com/missing"
	"example.com/m/api"
)

type Value struct{}

func (Value) Close() (err error)                          { return nil }
func (Value) Get(k string, o ...int) (b []uint8, e error) { return nil, nil }

type Pointer struct{}

func (*Pointer) Close() error                          { return nil }
func (*Pointer) Get(string, ...int) (api.Bytes, error) { return nil, nil }

type Embeds struct{ *Pointer }

type EmbedsValue struct{ Pointer }

type EmbedsIface struct{ api.Store }

type Wider interface {
	api.Store
	More()
}

type Defined Value // no methods

type Field struct {
	Get func(string, ...int) ([]byte, error)
	io.Closer
}

type NotVariadic struct{ io.Closer }

func (NotVariadic) Get(string, []int) ([]byte, error) { return nil, nil }

type Ambiguous struct {
	Value
	Pointer
}

type Unknown struct{ missing.Base }

type hides struct{}

func (hides) hidden() {}

type Ints struct{}

func (Ints) Get(int) string     { return "" }
func (Ints) Same(int, int) bool { return true }

type Mixed struct{}

func (Mixed) Get(int) string        { return "" }
func (Mixed) Same(int, string) bool { return true }

type Generic[A comparable] struct{}

func (Generic[X]) Get(X) []X      { return nil }
func (Generic[Y]) Same(a, b Y) bool { return a == b }

type SameMissing struct{}

func (SameMissing) Do(missing.T) {}

type OtherMissing struct{}

func (OtherMissing) Do(missing.U) {}

type Doer struct{}

func (Doer) Do(f func(map[string]*io.Reader) int, c [2]chan<- struct{ A, B int }) interface{ Close() (e error) } {
	return nil
}

func use(s api.Store, w Wider, e EmbedsIface, v Value, anon interface{ Close() error }, c io.Closer) {
	s.Close()    // via api.Store
	w.Close()    // via the wider interface, which Value lacks More for
	e.Close()    // via the embedded api.Store
	v.Close()    // direct
	anon.Close() // via an unnamed interface
	c.Close()    // via io.Closer
}
`,
}

// typeNames lists the types found, with * where only a pointer fits.
func typeNames(r *Impls) []string {
	var out []string
	for _, i := range r.Types {
		star := ""
		if i.Pointer {
			star = "*"
		}
		out = append(out, star+i.name)
	}
	return out
}

func TestImpl(t *testing.T) {
	n := writeModule(t, implFiles)
	for symbol, want := range map[string][]string{
		"api.Store":  {"Value", "*Pointer", "Embeds", "*EmbedsValue", "EmbedsIface", "Wider", "? Unknown"},
		"api.Hidden": {"? Unknown"}, // hides.hidden belongs to another package
		"api.Getter": {"Ints", "Generic", "? Unknown"},
		"api.Opaque": {"SameMissing", "? Unknown", "? OtherMissing"},
		"api.Funcs":  {"Doer", "? Unknown"},
		"io.Closer":  {"Store", "Value", "*Pointer", "Embeds", "*EmbedsValue", "EmbedsIface", "Wider", "Field", "NotVariadic", "? Unknown"},
	} {
		r, err := n.Impl(symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := typeNames(r)
		for _, i := range r.Undecided {
			if i.Reason == "" {
				t.Errorf("Impl(%s): %s is undecided without a reason", symbol, i.Symbol)
			}
			got = append(got, "? "+i.name)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Impl(%s) mismatch (-want +got):\n%s", symbol, diff)
		}
	}

	r, err := n.Impl("api.Store", 1)
	if err != nil {
		t.Fatal(err)
	}
	r.Types[0].File = "changed"
	if r, err = n.Impl("api.Store", 1); err != nil {
		t.Fatal(err)
	}
	if got := r.Types[0].File; got != "impl/impl.go" {
		t.Errorf("a caller's change shows in the next answer: %s", got)
	}
	if len(r.Types) != 1 || r.Total != 6 {
		t.Errorf("limit 1 gave %d of %d, want 1 of 6", len(r.Types), r.Total)
	}
	for symbol, want := range map[string]string{
		"api.Number":     "constraint",
		"api.Any":        "every type",
		"impl.Value":     "not an interface",
		"impl.Value.Get": "is a method",
	} {
		if _, err := n.Impl(symbol, 0); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Impl(%s): error %v, want one with %q", symbol, err, want)
		}
	}
}

// TestImplEmbedding covers how methods reach a type through what it embeds.
func TestImplEmbedding(t *testing.T) {
	n := writeModule(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.26\n",
		"a.go": `package m

type I interface{ M() }

type J interface{ I }

type T struct{}

func (*T) M() {}

type W struct{ T }

type Shallow struct { // J.M is shallower than W.T.M
	J
	W
}

type Clash struct { // J.M and T.M are at the same depth
	J
	T
}

type Twice interface { // the same method twice is no clash
	I
	J
}

type EmbedsTwice struct{ Twice }

type PtrAlias = *T

type ViaAlias struct{ PtrAlias }

type Loop interface{ Loop }

type EmbedsLoop struct{ Loop }

type PtrI *I

type PtrS *ViaAlias

type Err interface{ Error() string }

type EmbedsErr struct{ error }

type MyErr struct{}

func (MyErr) Error() string { return "" }

func use(err error, e EmbedsErr) string {
	return err.Error() +
		e.Error()
}
`,
	})
	for symbol, want := range map[string][]string{
		"I":   {"J", "*T", "*W", "Shallow", "Twice", "EmbedsTwice", "ViaAlias"},
		"Err": {"EmbedsErr", "MyErr"},
	} {
		r, err := n.Impl(symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := typeNames(r)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Impl(%s) mismatch (-want +got):\n%s", symbol, diff)
		}
		if len(r.Undecided) > 0 {
			t.Errorf("Impl(%s): %d undecided", symbol, len(r.Undecided))
		}
	}
	if _, err := n.Impl("PtrI", 0); err == nil || !strings.Contains(err.Error(), "not an interface") {
		t.Errorf("Impl(PtrI): error %v", err)
	}
	r, err := n.Refs("MyErr.Error", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Via) != 2 || r.Via[0].Interface != "error" || r.Via[1].Interface != "error" {
		t.Errorf("calls through error: %v", lines(r.Via))
	}
}

func TestRefsViaInterface(t *testing.T) {
	r, err := writeModule(t, implFiles).Refs("impl.Value.Close", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Refs) != 1 || r.Refs[0].Text != "v.Close()    // direct" {
		t.Errorf("direct references: %v", lines(r.Refs))
	}
	got := map[string]string{}
	for _, ref := range r.Via {
		recv, _, _ := strings.Cut(ref.Text, ".")
		got[recv] = ref.Interface
	}
	want := map[string]string{
		"s":    "example.com/m/api.Store",
		"e":    "example.com/m/api.Store",
		"anon": "interface{ Close() error }",
		"c":    "io.Closer",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("calls through an interface mismatch (-want +got):\n%s", diff)
	}
	if r.ViaTotal != len(want) || len(r.Undecided) > 0 {
		t.Errorf("total %d, undecided %v", r.ViaTotal, lines(r.Undecided))
	}
}
