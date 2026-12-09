package namesuggest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCandidates(t *testing.T) {
	var c Collector
	c.AddAll([]string{"foo3", "foo1", "foo2", "foo4", "bar", "foo1", "$tmp", ".imp:x"})

	if diff := cmp.Diff([]string{"foo1", "foo2", "foo3", "foo4"}, c.Candidates("foo", 0)); diff != "" {
		t.Fatalf("candidates (-want +got):\n%s", diff)
	}
	if got := c.Candidates("zzzz", 0); len(got) != 0 {
		t.Fatalf("distance-2 candidates = %v, want none", got)
	}
	if got := (&Collector{}).Candidates("length", 0); len(got) != 0 {
		t.Fatalf("empty collector candidates = %v, want none", got)
	}
}

func TestCandidatesKeepWritableUnderscoreNames(t *testing.T) {
	var c Collector
	c.Add("__len")
	if diff := cmp.Diff([]string{"__len"}, c.Candidates("_len", 0)); diff != "" {
		t.Fatalf("underscore-name candidates (-want +got):\n%s", diff)
	}
}

func TestCandidatesTransposeAndMinRunes(t *testing.T) {
	var c Collector
	c.Add("length")
	if diff := cmp.Diff([]string{"length"}, c.Candidates("lenght", 0)); diff != "" {
		t.Fatalf("transposition candidate (-want +got):\n%s", diff)
	}
	if got := c.Candidates("le", 3); len(got) != 0 {
		t.Fatalf("short-name candidates = %v, want none", got)
	}
}

func TestSuffix(t *testing.T) {
	for _, tt := range []struct {
		candidates []string
		want       string
	}{
		{nil, ""},
		{[]string{"Println"}, " (did you mean `Println`?)"},
		{[]string{"A", "B"}, " (did you mean `A` or `B`?)"},
		{[]string{"A", "B", "C"}, " (did you mean one of `A`, `B`, or `C`?)"},
		{[]string{"A", "B", "C", "D"}, " (did you mean one of `A`, `B`, or `C`?)"},
	} {
		if diff := cmp.Diff(tt.want, Suffix(tt.candidates)); diff != "" {
			t.Errorf("Suffix(%v) (-want +got):\n%s", tt.candidates, diff)
		}
	}
}
