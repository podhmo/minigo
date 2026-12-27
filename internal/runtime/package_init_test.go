package runtime

import (
	"testing"

	"github.com/podhmo/minigo/syntax"
)

// TestImportsSkipsPackageBeingIndexed: the loader publishes a package before
// it has written the package's imports, so nobody may read them until
// indexing ends. The race detector sees a read that comes too early.
func TestImportsSkipsPackageBeingIndexed(t *testing.T) {
	ref := func(p *Package) *ImportRef {
		r := &ImportRef{Path: p.Path, Load: func(string) (*Package, error) { return p, nil }}
		if _, err := MaterializeImport(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	target := &Package{Path: "target"}
	mid := &Package{Path: "mid"}
	MarkIndexed(mid)
	top := &Package{Path: "top"}
	top.Imports = map[*syntax.File][]*ImportRef{nil: {ref(mid)}}

	written := make(chan struct{})
	go func() {
		defer close(written)
		mid.Imports = map[*syntax.File][]*ImportRef{nil: {ref(target)}}
	}()
	if Imports(top, target) {
		t.Error("used the imports of a package being indexed")
	}
	<-written
	FinishIndexing(mid)
	if !Imports(top, target) {
		t.Error("missed an import through an indexed package")
	}
}
