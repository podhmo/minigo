package vm

import (
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// iterPool recycles range iterators: a loop that runs to completion
// hands its Iterator back (OpRangeNext's exit branch); a loop left by
// break, goto or panic abandons its iterator to the GC instead. The
// local cell holding the dead iterator is never read again — OpIterInit
// overwrites it when the loop is re-entered — so handing the object to
// a later loop is invisible. 'f' (range-over-func) iterators are
// allocated from the pool but never returned: an escaped yield closure
// can reference them past the loop's end.
var iterPool = sync.Pool{New: func() any { return &runtime.Iterator{} }}

func mkIter(it runtime.Iterator) *runtime.Iterator {
	p := iterPool.Get().(*runtime.Iterator)
	*p = it
	return p
}

func freeIter(it *runtime.Iterator) {
	*it = runtime.Iterator{}
	iterPool.Put(it)
}

// compactSliceIterator iterates compact byte backing without
// materializing one runtime value per byte. Array values still iterate
// a snapshot copy; slices share their backing like Go.
func compactSliceIterator(c *runtime.Slice, viaPtr bool) *runtime.Iterator {
	cp := *c
	if !viaPtr && runtime.ArrayTypedef(c.Typ) {
		cp = *c.CloneBacking()
	}
	return mkIter(runtime.Iterator{Kind: 's', Slice: &cp, Limit: int(cp.Len())})
}
