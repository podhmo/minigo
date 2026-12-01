package helper

import "testing"

func logResult(t *testing.T) {
	t.Helper()
	t.Log("from helper")
}

func TestHelper(t *testing.T) {
	logResult(t)
}

func logIface(t testing.TB) {
	t.Helper()
	t.Log("from iface helper")
}

func TestHelperInterface(t *testing.T) {
	logIface(t)
}
