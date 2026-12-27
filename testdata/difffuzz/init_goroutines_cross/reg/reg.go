package reg

import "sync"

type Namer interface{ Name() string }

var (
	mu     sync.Mutex
	namers []Namer
)

func Register(n Namer) {
	mu.Lock()
	defer mu.Unlock()
	namers = append(namers, n)
}

func All() []Namer {
	mu.Lock()
	defer mu.Unlock()
	return append([]Namer(nil), namers...)
}
