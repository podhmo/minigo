package main

// importmgr exercises the importmanager intrinsic: scripts generating
// code share the host alias rules (keyword escape, collision numbering,
// Qualify).
import "github.com/podhmo/minigo/pkg/importmanager"

func AliasRun() string {
	im := importmanager.New("example.com/m/gen")
	a := im.Add("example.com/m/foo", "")
	b := im.Add("example.com/m/bar", "foo")
	return a + "|" + b + "|" + im.Qualify("example.com/m/baz", "T")
}

func main() {}

// ManagerRef names the Manager type explicitly — the bound table must
// carry it, not only New.
func ManagerRef() string {
	var im importmanager.Manager
	_ = &im
	return "ok"
}
