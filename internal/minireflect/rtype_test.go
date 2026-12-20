package minireflect

import (
	"reflect"
	stdruntime "runtime"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

// recNodes recurs through its own element — hostTypeOf must not walk
// the shape forever.
type recNodes []recNodes

func TestHostTypeOfRecursiveHostType(t *testing.T) {
	e := &Env{}
	if got := e.hostTypeOf(reflect.TypeOf(recNodes{})); got == nil {
		t.Fatal("hostTypeOf returned nil")
	}
}

func TestGrowCompactBytesDoesNotMaterialize(t *testing.T) {
	e := &Env{}
	et := runtime.BasicTypedef("byte")
	td := &runtime.TypeDef{Kind: runtime.KindSlice, Elem: et}
	s := runtime.NewByteSlice(make([]byte, 1<<20), td)
	cell := &runtime.Cell{Elem: s, Typ: td}
	v := e.wrap(nil, s, cell, td)
	v.Grow(0)

	stdruntime.GC()
	var before, after stdruntime.MemStats
	stdruntime.ReadMemStats(&before)
	for i := 0; i < 10; i++ {
		v.Grow(0)
	}
	stdruntime.ReadMemStats(&after)
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 1<<20 {
		t.Fatalf("Grow(0) allocated %d bytes across 10 calls", delta)
	}
}
