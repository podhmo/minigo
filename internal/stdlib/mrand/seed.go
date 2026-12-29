package mrand

import (
	"go/version"
	"math/rand"
	"sync"
	"sync/atomic"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// seedWorks reports whether rand.Seed seeds the global source in a main
// module of language version lang. It does nothing since Go 1.24 (GODEBUG
// randseednop=1 is the default from there on); an unknown version is a new
// one.
func seedWorks(lang string) bool {
	return lang != "" && version.Compare("go"+lang, "go1.24") < 0
}

// seedable adds the functions of the global source for a program whose
// rand.Seed works. The host's own rand.Seed follows the version of the
// host program and would seed it for everybody.
func seedable(tbl map[string]runtime.Value) {
	var seeded atomic.Pointer[rand.Rand]
	bind := func(name string, fn any) { tbl[name] = stdlib.WrapBind("rand."+name, fn) }
	bind("Seed", func(seed int64) {
		seeded.Store(rand.New(&lockedSource{src: rand.NewSource(seed).(rand.Source64)}))
	})
	bind("ExpFloat64", global(&seeded, rand.ExpFloat64, (*rand.Rand).ExpFloat64))
	bind("Float32", global(&seeded, rand.Float32, (*rand.Rand).Float32))
	bind("Float64", global(&seeded, rand.Float64, (*rand.Rand).Float64))
	bind("Int", global(&seeded, rand.Int, (*rand.Rand).Int))
	bind("Int31", global(&seeded, rand.Int31, (*rand.Rand).Int31))
	bind("Int31n", globalN(&seeded, rand.Int31n, (*rand.Rand).Int31n))
	bind("Int63", global(&seeded, rand.Int63, (*rand.Rand).Int63))
	bind("Int63n", globalN(&seeded, rand.Int63n, (*rand.Rand).Int63n))
	bind("Intn", globalN(&seeded, rand.Intn, (*rand.Rand).Intn))
	bind("NormFloat64", global(&seeded, rand.NormFloat64, (*rand.Rand).NormFloat64))
	bind("Perm", globalN(&seeded, rand.Perm, (*rand.Rand).Perm))
	bind("Uint32", global(&seeded, rand.Uint32, (*rand.Rand).Uint32))
	bind("Uint64", global(&seeded, rand.Uint64, (*rand.Rand).Uint64))
	bind("Shuffle", func(n int, swap func(i, j int)) {
		if r := seeded.Load(); r != nil {
			r.Shuffle(n, swap)
			return
		}
		rand.Shuffle(n, swap)
	})
	var mu sync.Mutex // Rand.Read keeps the unused bytes of a number
	tbl["Read"] = read(func(p []byte) (int, error) {
		if r := seeded.Load(); r != nil {
			mu.Lock()
			defer mu.Unlock()
			return r.Read(p)
		}
		//lint:ignore SA1019 mirrors the deprecated stdlib symbol for script parity
		return rand.Read(p)
	})
}

// global is the package function fn, or the method m of the seeded
// generator once there is one.
func global[T any](seeded *atomic.Pointer[rand.Rand], fn func() T, m func(*rand.Rand) T) func() T {
	return func() T {
		if r := seeded.Load(); r != nil {
			return m(r)
		}
		return fn()
	}
}

// globalN is [global] for a function with a bound.
func globalN[N, T any](seeded *atomic.Pointer[rand.Rand], fn func(N) T, m func(*rand.Rand, N) T) func(N) T {
	return func(n N) T {
		if r := seeded.Load(); r != nil {
			return m(r, n)
		}
		return fn(n)
	}
}

// lockedSource is a source that goroutines share.
type lockedSource struct {
	mu  sync.Mutex
	src rand.Source64
}

func (s *lockedSource) Int63() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.src.Int63()
}

func (s *lockedSource) Uint64() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.src.Uint64()
}

func (s *lockedSource) Seed(seed int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.src.Seed(seed)
}
