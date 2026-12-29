package vm

import (
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// slotTIDs lists the TypeIDs of the slots site remembers, newest first.
func slotTIDs(site *bytecode.GlobalSite) (tids []runtime.TypeID) {
	slot, _ := site.Cache.Load().(*selectSlot)
	for ; slot != nil; slot = slot.next {
		tids = append(tids, slot.tid)
	}
	return tids
}

// checkSelectN selects N on st through site and compares the answer.
func checkSelectN(t *testing.T, v *VM, site *bytecode.GlobalSite, st *runtime.Struct, want runtime.Value) {
	t.Helper()
	fn := &runtime.Function{Chunk: selectNChunk(site, st), Pkg: &runtime.Package{}}
	if got, err := v.Call(fn, nil); err != nil {
		t.Fatalf("%s.N: %v", st.Def.Name, err)
	} else if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("%s.N (-want +got):\n%s", st.Def.Name, diff)
	}
}

// TestSelectSiteCache exercises OpSelect's per-site cache: the slot keys
// on the receiver typedef's TypeID, so one instruction resolving the
// same member name on two struct types keeps a slot for each and still
// answers correctly — and parallel VMs share the slot safely.
func TestSelectSiteCache(t *testing.T) {
	defA := &runtime.TypeDef{Name: "A", Kind: runtime.KindStruct, Fields: []string{"Tag", "N"}}
	defB := &runtime.TypeDef{Name: "B", Kind: runtime.KindStruct, Fields: []string{"N", "Tag"}}
	tids := map[*runtime.TypeDef]runtime.TypeID{defA: "tidA", defB: "tidB"}
	mkVM := func() *VM {
		v := &VM{}
		v.H.TypeIDOf = func(td *runtime.TypeDef) runtime.TypeID { return tids[td] }
		return v
	}

	site := &bytecode.GlobalSite{}
	a := &runtime.Struct{Def: defA, Fields: []runtime.Value{"x", int64(7)}}
	b := &runtime.Struct{Def: defB, Fields: []runtime.Value{int64(9), "y"}}
	// each chunk selects N on its own receiver; both share one site,
	// like one instruction under polymorphic dispatch.
	call := func(v *VM, recv runtime.Value) (runtime.Value, error) {
		return v.Call(&runtime.Function{Chunk: selectNChunk(site, recv), Pkg: &runtime.Package{}}, nil)
	}

	t.Run("alternating typedefs at one site", func(t *testing.T) {
		v := mkVM()
		for i, tc := range []struct {
			recv *runtime.Struct
			want runtime.Value
			tids []runtime.TypeID // the slots after the call, newest first
		}{
			{a, int64(7), []runtime.TypeID{"tidA"}},         // miss: resolve, store A's slot
			{b, int64(9), []runtime.TypeID{"tidB", "tidA"}}, // tid mismatch: resolve B (N at index 0)
			{a, int64(7), []runtime.TypeID{"tidB", "tidA"}}, // A's slot is still there (index 1)
		} {
			checkSelectN(t, v, site, tc.recv, tc.want)
			if diff := cmp.Diff(tc.tids, slotTIDs(site)); diff != "" {
				t.Fatalf("call %d slot tids (-want +got):\n%s", i, diff)
			}
		}
	})

	t.Run("a site remembers a bounded number of typedefs", func(t *testing.T) {
		v := &VM{}
		v.H.TypeIDOf = func(td *runtime.TypeDef) runtime.TypeID { return runtime.TypeID(td.Name) }
		site := &bytecode.GlobalSite{}
		for i := range 2*maxSelectSlots + 1 {
			def := &runtime.TypeDef{Name: string(rune('A' + i)), Kind: runtime.KindStruct, Fields: []string{"N"}}
			checkSelectN(t, v, site, &runtime.Struct{Def: def, Fields: []runtime.Value{int64(i)}}, int64(i))
			if n := len(slotTIDs(site)); n > maxSelectSlots {
				t.Fatalf("call %d: %d slots, want at most %d", i, n, maxSelectSlots)
			}
		}
	})

	t.Run("unidentifiable typedefs never share a slot", func(t *testing.T) {
		// TypeIDOf's "?" marks a typedef it cannot identify — two
		// unrelated types share it, so the site must not key on it.
		defC := &runtime.TypeDef{Name: "C", Kind: runtime.KindStruct, Fields: []string{"Tag", "N"}}
		defD := &runtime.TypeDef{Name: "D", Kind: runtime.KindStruct, Fields: []string{"N", "Tag"}}
		v := &VM{}
		v.H.TypeIDOf = func(td *runtime.TypeDef) runtime.TypeID { return "?" }
		site := &bytecode.GlobalSite{}
		c := &runtime.Struct{Def: defC, Fields: []runtime.Value{"x", int64(7)}}
		d := &runtime.Struct{Def: defD, Fields: []runtime.Value{int64(9), "y"}}
		for i, tc := range []struct {
			recv *runtime.Struct
			want runtime.Value
		}{{c, int64(7)}, {d, int64(9)}, {c, int64(7)}} {
			got, err := v.Call(&runtime.Function{Chunk: selectNChunk(site, tc.recv), Pkg: &runtime.Package{}}, nil)
			if err != nil {
				t.Fatalf("call %d: %v", i, err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("call %d result (-want +got):\n%s", i, diff)
			}
			if site.Cache.Load() != nil {
				t.Fatalf("call %d: a '?' typedef must not fill the slot", i)
			}
		}
	})

	t.Run("concurrent selects share the slot", func(t *testing.T) {
		const n = 8
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := range n {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				v := mkVM()
				recv := &runtime.Struct{Def: defA, Fields: []runtime.Value{"t", int64(i)}}
				for range 200 {
					got, err := call(v, recv)
					if err != nil {
						errs <- err
						return
					}
					if diff := cmp.Diff(int64(i), got); diff != "" {
						errs <- &testErr{msg: diff}
						return
					}
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	})
}

// selectNChunk builds the chunk the select-site subtests run: one
// instruction selects member "N" on recv through site.
func selectNChunk(site *bytecode.GlobalSite, recv runtime.Value) *bytecode.Chunk {
	return &bytecode.Chunk{
		Consts: []any{recv, "N"},
		Sites:  []*bytecode.GlobalSite{site},
		Code: []bytecode.Instruction{
			{Op: bytecode.OpConst, A: 0},
			{Op: bytecode.OpSelect, A: 1, C: 0},
			{Op: bytecode.OpReturn, A: 1},
		},
	}
}

// TestInstantiateSite covers the OpInstantiate memo's guards: a chunk
// with no Sites runs without one (hand-built bytecode), and a slot
// pinned on (base, targs) identity still misses once the base's
// declaring env redeclares — instTypeKey reads constraint names that a
// REPL redeclare repoints without changing either pointer.
func TestInstantiateSite(t *testing.T) {
	t.Run("chunk without sites instantiates", func(t *testing.T) {
		gen := &runtime.BuiltinFunc{
			Name: "mk",
			GenFn: func(vm runtime.VMCaller, targs, args []runtime.Value) (runtime.Value, error) {
				return targs[0], nil
			},
		}
		want := &runtime.TypeDef{Name: "int", Kind: runtime.KindNamedBasic}
		chunk := &bytecode.Chunk{
			Consts: []any{gen, want},
			Code: []bytecode.Instruction{
				{Op: bytecode.OpConst, A: 0},
				{Op: bytecode.OpConst, A: 1},
				{Op: bytecode.OpInstantiate, A: 1},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		got, err := (&VM{}).Call(&runtime.Function{Chunk: chunk, Pkg: &runtime.Package{}}, nil)
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		inst, ok := got.(*runtime.BuiltinFunc)
		if !ok {
			t.Fatalf("want *BuiltinFunc, got %T", got)
		}
		r, err := inst.Fn(nil, nil)
		if err != nil {
			t.Fatalf("inst call: %v", err)
		}
		if r != want {
			t.Fatalf("want %p, got %p", want, r)
		}
	})

	t.Run("env redeclare invalidates the slot", func(t *testing.T) {
		env := runtime.NewEnv()
		base := &runtime.TypeDef{Name: "C", Kind: runtime.KindStruct}
		arg := &runtime.TypeDef{Name: "int", Kind: runtime.KindNamedBasic}
		s := &instSiteSlot{base: base, env: env, gen: env.Gen(), targs: []runtime.Value{arg}}
		if !s.match(base, []runtime.Value{arg}) {
			t.Fatal("same gen must match")
		}
		env.Touch() // a constraint redeclare bumps the declaring env's generation
		if s.match(base, []runtime.Value{arg}) {
			t.Fatal("new gen must miss even with identical pointers")
		}
	})
}

type testErr struct{ msg string }

func (e *testErr) Error() string { return e.msg }
