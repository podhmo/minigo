package vm

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// switchChunk is
//
//	func(n int) string {
//		switch n {
//		case x:
//			return "x"
//		case 7:
//			return "7"
//		}
//		return "none"
//	}
func switchChunk() *bytecode.Chunk {
	return &bytecode.Chunk{
		Code: []bytecode.Instruction{
			0:  {Op: bytecode.OpSwitch, A: 0, C: 0},
			1:  {Op: bytecode.OpLocal, A: 0},
			2:  {Op: bytecode.OpGlobal, A: 0, C: 1},
			3:  {Op: bytecode.OpBinary, A: int32(bytecode.BinEql)},
			4:  {Op: bytecode.OpCaseTrue, A: 10, B: 0},
			5:  {Op: bytecode.OpLocal, A: 0},
			6:  {Op: bytecode.OpConst, A: 1},
			7:  {Op: bytecode.OpBinary, A: int32(bytecode.BinEql)},
			8:  {Op: bytecode.OpCaseTrue, A: 12, B: 0},
			9:  {Op: bytecode.OpCaseNone, A: 14, B: 0},
			10: {Op: bytecode.OpConst, A: 0},
			11: {Op: bytecode.OpReturn, A: 1},
			12: {Op: bytecode.OpConst, A: 2},
			13: {Op: bytecode.OpReturn, A: 1},
			14: {Op: bytecode.OpConst, A: 3},
			15: {Op: bytecode.OpReturn, A: 1},
		},
		Consts:  []any{"x", int64(7), "7", "none"},
		NLocals: 1,
		NParams: 1,
		Sites:   []*bytecode.GlobalSite{{}, {}},
	}
}

func TestSwitchRemembersCases(t *testing.T) {
	call := func(t *testing.T, ch *bytecode.Chunk, env *runtime.Env, n int64, want string) {
		t.Helper()
		fn := &runtime.Function{Chunk: ch, Pkg: &runtime.Package{PackageInstance: runtime.PackageInstance{Globals: env}}}
		for range 2 {
			got, err := (&VM{}).Call(fn, []runtime.Value{n})
			if err != nil {
				t.Fatalf("f(%d): %v", n, err)
			}
			if diff := cmp.Diff(runtime.Value(want), got); diff != "" {
				t.Fatalf("f(%d) (-want +got):\n%s", n, diff)
			}
		}
	}
	known := func(ch *bytecode.Chunk) map[int]int {
		res := map[int]int{}
		if c, _ := ch.Sites[0].Cache.Load().(*caseTable); c != nil {
			for i := range c.to {
				if to := c.to[i].Load(); to != 0 {
					res[i] = int(to)
				}
			}
		}
		return res
	}

	t.Run("constant", func(t *testing.T) {
		ch, env := switchChunk(), runtime.NewEnv()
		env.Set("x", &runtime.Cell{Elem: int64(3), ReadOnly: true})
		for n, want := range map[int64]string{3: "x", 7: "7", 40: "none", -1: "none", 5000: "none"} {
			call(t, ch, env, n, want)
		}
		if diff := cmp.Diff(map[int]int{3: 10, 7: 12, 40: 14}, known(ch)); diff != "" {
			t.Errorf("remembered (-want +got):\n%s", diff)
		}

		// another declaration of x
		env.Set("x", &runtime.Cell{Elem: int64(40), ReadOnly: true})
		call(t, ch, env, 3, "none")
		call(t, ch, env, 40, "x")

		// the same code in another package
		other := runtime.NewEnv()
		other.Set("x", &runtime.Cell{Elem: int64(7), ReadOnly: true})
		call(t, ch, other, 7, "x")
		call(t, ch, env, 7, "7")
	})

	t.Run("variable", func(t *testing.T) {
		ch, env := switchChunk(), runtime.NewEnv()
		x := &runtime.Cell{Elem: int64(3)}
		env.Set("x", x)
		call(t, ch, env, 3, "x")
		x.Elem = int64(4)
		call(t, ch, env, 3, "none")
		call(t, ch, env, 4, "x")
		if diff := cmp.Diff(map[int]int{}, known(ch)); diff != "" {
			t.Errorf("remembered (-want +got):\n%s", diff)
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		ch, env := switchChunk(), runtime.NewEnv()
		env.Set("x", &runtime.Cell{Elem: int64(3), ReadOnly: true})
		fn := &runtime.Function{Chunk: ch, Pkg: &runtime.Package{PackageInstance: runtime.PackageInstance{Globals: env}}}
		for range 4 {
			t.Run("vm", func(t *testing.T) {
				t.Parallel()
				v := &VM{}
				for n := range int64(200) {
					want := map[int64]string{3: "x", 7: "7"}[n%100]
					if want == "" {
						want = "none"
					}
					if got, err := v.Call(fn, []runtime.Value{n % 100}); err != nil || got != runtime.Value(want) {
						t.Errorf("f(%d) = %v, %v; want %s", n%100, got, err, want)
					}
				}
			})
		}
	})
}
