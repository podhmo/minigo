package stdtrace

import (
	"os"
	"strings"
	"testing"
)

func TestStdTrace(t *testing.T) {
	os.Unsetenv("MINIGO_TRACEBACK")
	_ = strings.Repeat("a", -1)
}
