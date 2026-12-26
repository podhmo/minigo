package externalfail_test

import "testing"

func TestFails(t *testing.T) { t.Error("boom") }
