package lib

import "testing"

func TestUnused(t *testing.T) {
	if Unused() != 1 {
		t.Fatal()
	}
}

// ExportedForTest is the export_test.go idiom.
var ExportedForTest = Unused
