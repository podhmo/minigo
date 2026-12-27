package dotuser

import . "github.com/podhmo/minigo/testdata/lazypin/surface"

func Unrelated() int { return helper(1) }

func helper(n int) int { return n }

func Builtin() int { return len([]int{1, 2}) }

func DotType() int { return T{X: 3}.X }

func DotValue() int { return Touched }

func DotBranch(c bool) int {
	if c {
		return Touched
	}
	return 1
}
