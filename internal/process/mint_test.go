package process

import "testing"

// mintProbe is an entry that counts how often its liveness is asked for.
type mintProbe struct {
	dead   bool
	probes *int
}

func (e *mintProbe) Dead() bool { *e.probes++; return e.dead }

func TestUintptrTable(t *testing.T) {
	const n = 20 * uintMintCap
	p := New()
	probes := 0
	add := func(addr uint64, dead bool) {
		p.UpsertUintptr(addr, func() any { return &mintProbe{dead, &probes} }, func(any) { t.Errorf("%d merged", addr) })
	}
	has := func(addr uint64) bool {
		_, ok := p.ReviveUintptr(addr, func(e any) (any, bool) { return e, true })
		return ok
	}

	// an address whose first referent died belongs to the second alone
	add(1, true)
	for i := range uint64(uintMintCap - 1) {
		add(100+i, false)
	}
	add(1, false)
	for i := range uint64(uintMintCap - 1) {
		add(1_000_000+i, false)
	}
	if !has(1) {
		t.Error("an entry went with an earlier one of its address")
	}

	probes = 0
	for i := range uint64(n) {
		add(2_000_000+i, false)
	}
	if probes > 10*n {
		t.Errorf("%d probes for %d live entries", probes, n)
	}
	for i := range uint64(uintMintCap) {
		if a := 2_000_000 + n - 1 - i; !has(a) {
			t.Fatalf("the entry %d before the last is gone", i)
		}
	}
	if got := len(p.mints.m); got > uintMintCap+uintMintSlack {
		t.Errorf("%d entries", got)
	}
}
