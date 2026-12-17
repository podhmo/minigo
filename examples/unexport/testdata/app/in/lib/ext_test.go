package lib_test

import (
	"testing"

	"example.com/app/lib"
)

func TestExported(t *testing.T) {
	_ = lib.ExportedForTest
}
