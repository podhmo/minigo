package external_test

import (
	"os"
	"testing"

	"github.com/podhmo/minigo/internal/testrun/testdata/external"
	"github.com/podhmo/minigo/internal/testrun/testdata/external/user"
)

// TestSame shares its name with an internal test; both run.
func TestSame(t *testing.T) { t.Log("external", external.V()) }

// TestVariant checks that user sees the same variant as this package.
func TestVariant(t *testing.T) {
	external.SetV(7)
	if external.V() != 7 || user.V() != 7 {
		t.Errorf("external.V() = %d, user.V() = %d, want 7", external.V(), user.V())
	}
	if _, ok := user.Temp().(external.Temp); !ok {
		t.Errorf("user.Temp() is a %T", user.Temp())
	}
	if _, err := os.Stat("ext.go"); err != nil {
		t.Error(err)
	}
}
