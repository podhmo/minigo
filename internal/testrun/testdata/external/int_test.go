package external

import "testing"

func TestSame(t *testing.T) { t.Log("internal", V()) }

func TestInternalSets(t *testing.T) { SetV(5) }
