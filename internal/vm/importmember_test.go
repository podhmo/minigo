package vm

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// TestImportMemberSite covers when a site may keep what `pkg.N` resolved to.
func TestImportMemberSite(t *testing.T) {
	newRef := func(p *runtime.Package) *runtime.ImportRef {
		return &runtime.ImportRef{Path: p.Path, Load: func(string) (*runtime.Package, error) { return p, nil }}
	}
	read := func(t *testing.T, site *bytecode.GlobalSite, ref *runtime.ImportRef, want runtime.Value) {
		t.Helper()
		got, err := (&VM{}).Call(&runtime.Function{Chunk: selectNChunk(site, ref), Pkg: &runtime.Package{}}, nil)
		if err != nil {
			t.Fatalf("read N: %v", err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("read N (-want +got):\n%s", diff)
		}
	}

	t.Run("a new binding replaces the kept one", func(t *testing.T) {
		p := &runtime.Package{Path: "p", Name: "p", Globals: runtime.NewEnv()}
		runtime.MarkHostReady(p)
		ref, site := newRef(p), &bytecode.GlobalSite{}
		p.Globals.Set("N", int64(1))
		read(t, site, ref, int64(1))
		if site.Cache.Load() == nil {
			t.Fatal("the site kept nothing for an initialized package")
		}
		read(t, site, ref, int64(1))
		cell := &runtime.Cell{Elem: int64(2)}
		p.Globals.Set("N", cell)
		read(t, site, ref, int64(2))
		cell.Elem = int64(3) // an assignment changes no binding
		read(t, site, ref, int64(3))
		if slot := site.Cache.Load().(*selectSlot); slot.member.cell != cell || slot.member.val != nil {
			t.Fatalf("slot = %+v, want the cell of the variable without a value", slot.member)
		}
	})

	t.Run("one site, two packages", func(t *testing.T) {
		site := &bytecode.GlobalSite{}
		var refs []*runtime.ImportRef
		for i := range 2 {
			p := &runtime.Package{Path: "p", Name: "p", Globals: runtime.NewEnv()}
			runtime.MarkHostReady(p)
			p.Globals.Set("N", int64(i))
			refs = append(refs, newRef(p))
		}
		for i := range 4 {
			read(t, site, refs[i%2], int64(i%2))
		}
	})

	t.Run("a package that is not ready is asked again", func(t *testing.T) {
		p := &runtime.Package{Path: "p", Name: "p", Globals: runtime.NewEnv()}
		p.Globals.Set("N", int64(1))
		site := &bytecode.GlobalSite{}
		read(t, site, newRef(p), int64(1))
		if site.Cache.Load() != nil {
			t.Fatal("the site kept a member of a package before its initialization")
		}
	})
}
