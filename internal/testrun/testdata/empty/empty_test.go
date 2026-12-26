package empty

import "testing"

func TestV(t *testing.T) {
	if V() != 1 {
		t.Fail()
	}
}
