package left

import (
	"time"

	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_cross/reg"
	"github.com/podhmo/minigo/testdata/difffuzz/init_goroutines_cross/right"
)

type namer struct{}

func (namer) Name() string { return prefix[:4] + suffix }

var Value = setup()

const prefix = "left" + "+"

var suffix = ""

func setup() string {
	reg.Register(namer{})
	time.Sleep(100 * time.Millisecond)
	return prefix + right.Value
}
