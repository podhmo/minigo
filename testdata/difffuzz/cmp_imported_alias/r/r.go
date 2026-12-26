package r

import (
	"time"

	"github.com/podhmo/minigo/testdata/difffuzz/cmp_imported_alias/q"
)

type B struct{ N int }

func (b *B) Read([]byte) (int, error) { return 0, nil }

// aliases of interface types
type Value = any
type Err = error
type Chained = Value
type QAny = q.Any
type QReader = q.Reader

// defined types over an interface named elsewhere
type QNamed q.Named
type Wrapped Value

// aliases of concrete types
type Int = int
type Duration = time.Duration
type DurationAgain = Duration
type PB = *B
type AB = B
type Any2 = *Value
type Dur2 = *Duration
type Ints = []int
