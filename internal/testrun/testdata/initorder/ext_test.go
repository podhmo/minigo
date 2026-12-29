package initorder_test

import (
	"testing"

	"github.com/podhmo/minigo/internal/testrun/testdata/initorder"
)

var usedAtInit bool

func init() { usedAtInit = initorder.Used }

func TestExternal(t *testing.T) {
	if usedAtInit {
		t.Error("init ran after the tests of the package")
	}
}
