package right

import (
	"time"

	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_cross/reg"
)

var Value = setup()

func setup() string {
	time.Sleep(50 * time.Millisecond)
	for _, n := range reg.All() {
		_ = n.Name()
	}
	return "right"
}
