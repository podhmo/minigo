package integrationtest

import (
	"context"
	"strings"
	"testing"

	"sync/atomic"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/integrationtest/hostseqiface"
	"github.com/podhmo/minigo/integrationtest/hosttaskelem"
	"github.com/podhmo/minigo/internal/runtime"
)

// Issue #1585: a host concrete value must satisfy an interpreted
// interface whose method set mentions a generic defined func type
// (iter.Seq[Node]); a different instantiated element type still rejects.
func TestHostConcreteSatisfiesInterpretedGenericIface(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/host", map[string]runtime.Value{
		"NewParagraph":         &runtime.GoValue{V: func() *hostseqiface.Paragraph { return &hostseqiface.Paragraph{} }},
		"NewWrong":             &runtime.GoValue{V: func() *hostseqiface.Wrong { return &hostseqiface.Wrong{} }},
		"NewEmbeddedImpl":      &runtime.GoValue{V: func() *hostseqiface.EmbeddedImpl { return &hostseqiface.EmbeddedImpl{} }},
		"NewOtherEmbeddedImpl": &runtime.GoValue{V: func() *hostseqiface.OtherEmbeddedImpl { return &hostseqiface.OtherEmbeddedImpl{} }},
		"NewRecursive":         &runtime.GoValue{V: func() *hostseqiface.Recursive { return &hostseqiface.Recursive{} }},
		"NewRecursiveList":     &runtime.GoValue{V: func() *hostseqiface.RecursiveList { return &hostseqiface.RecursiveList{} }},
		"NewCorrectTask":       &runtime.GoValue{V: func() *hostseqiface.CorrectTask { return &hostseqiface.CorrectTask{} }},
		"NewWrongTask":         &runtime.GoValue{V: func() *hostseqiface.WrongTask { return &hostseqiface.WrongTask{} }},
		"NewCorrectNestedTask": &runtime.GoValue{V: func() *hostseqiface.CorrectNestedTask { return &hostseqiface.CorrectNestedTask{} }},
		"NewWrongNestedTask":   &runtime.GoValue{V: func() *hostseqiface.WrongNestedTask { return &hostseqiface.WrongNestedTask{} }},
		"NewCorrectParagraphTask": &runtime.GoValue{V: func() *hostseqiface.CorrectParagraphTask {
			return &hostseqiface.CorrectParagraphTask{}
		}},
		"NewCorrectAtomicTask": &runtime.GoValue{V: func() *hostseqiface.CorrectAtomicTask { return &hostseqiface.CorrectAtomicTask{} }},
		"NewCorrectPtrTask":    &runtime.GoValue{V: func() *hostseqiface.CorrectPtrTask { return &hostseqiface.CorrectPtrTask{} }},
		"NewCorrectElemTask":   &runtime.GoValue{V: func() *hostseqiface.CorrectElemTask { return &hostseqiface.CorrectElemTask{} }},
		"NewCorrectTimePtrTask": &runtime.GoValue{V: func() *hostseqiface.CorrectTimePtrTask {
			return &hostseqiface.CorrectTimePtrTask{}
		}},
		"NewWrongRecursiveListInt": &runtime.GoValue{V: func() *hostseqiface.WrongRecursiveListInt {
			return &hostseqiface.WrongRecursiveListInt{}
		}},
		"NewCorrectSliceTask": &runtime.GoValue{V: func() *hostseqiface.CorrectSliceTask { return &hostseqiface.CorrectSliceTask{} }},
		"NewCorrectAnonCb":    &runtime.GoValue{V: func() *hostseqiface.CorrectAnonCb { return &hostseqiface.CorrectAnonCb{} }},
		"NewWrongAnonCb":      &runtime.GoValue{V: func() *hostseqiface.WrongAnonCb { return &hostseqiface.WrongAnonCb{} }},
		"NewWrongConcreteCb":  &runtime.GoValue{V: func() *hostseqiface.WrongConcreteCb { return &hostseqiface.WrongConcreteCb{} }},
		"NewCorrectNestedSliceTask": &runtime.GoValue{V: func() *hostseqiface.CorrectNestedSliceTask {
			return &hostseqiface.CorrectNestedSliceTask{}
		}},
		"NewCorrectPrivCb": &runtime.GoValue{V: func() *hostseqiface.CorrectPrivCb { return &hostseqiface.CorrectPrivCb{} }},
		"NewCorrectSelfCb": &runtime.GoValue{V: func() *hostseqiface.CorrectSelfCb { return &hostseqiface.CorrectSelfCb{} }},
		"NewCorrectSliceNodeTask": &runtime.GoValue{V: func() *hostseqiface.CorrectSliceNodeTask {
			return &hostseqiface.CorrectSliceNodeTask{}
		}},
		"NewCorrectGStr": &runtime.GoValue{V: func() *hostseqiface.CorrectGStr { return &hostseqiface.CorrectGStr{} }},
		"NewCorrectEmbIfaceNext": &runtime.GoValue{V: func() *hostseqiface.CorrectEmbIfaceNext {
			return &hostseqiface.CorrectEmbIfaceNext{}
		}},
		"NewCorrectWeirdTask": &runtime.GoValue{V: func() *hostseqiface.CorrectWeirdTask { return &hostseqiface.CorrectWeirdTask{} }},
		"NewWrongEmbIfaceNext": &runtime.GoValue{V: func() *hostseqiface.WrongEmbIfaceNext {
			return &hostseqiface.WrongEmbIfaceNext{}
		}},
		"NewCorrectNestedOrderNext": &runtime.GoValue{V: func() *hostseqiface.CorrectNestedOrderNext {
			return &hostseqiface.CorrectNestedOrderNext{}
		}},
	})
	e.Bind("example.com/aliastype", map[string]runtime.Value{
		"Paragraph": minigo.HostTypeOf(hostseqiface.Paragraph{}),
		"IntPtr":    minigo.HostTypeOf(atomic.Pointer[int]{}),
		"TimePtr":   minigo.HostTypeOf(atomic.Pointer[time.Time]{}),
	})
	e.Bind("hosttaskelem", map[string]runtime.Value{
		"Elem": minigo.HostTypeOf(hosttaskelem.Elem{}),
	})

	for _, fn := range []string{"Pass", "PassEmbedded", "PassRecursive", "PassRecursiveList", "PassTask", "PassAliasTask", "PassNestedTask", "PassParagraphTask", "PassAtomicTask", "PassPtrTask", "PassShortPathTask", "PassTimePtrTask", "PassSliceTask", "PassAnonCb", "PassNestedSliceTask", "PassGenTask", "PassPrivCb", "PassAliasSliceNodeTask", "PassGStr", "PassEmbIfaceNext", "PassWeirdAliasTask", "PassNestedOrderNext"} {
		got := run(t, e, "../testdata/hostifacebound", fn)
		if diff := cmp.Diff("ok", got); diff != "" {
			t.Fatalf("%s mismatch (-want +got):\n%s", fn, diff)
		}
	}

	for _, fn := range []string{"PassWrong", "PassWrongEmbedded", "PassWrongTask", "PassWrongNestedTask", "PassWrongRecursiveListInt", "PassWrongAnonCb", "PassWrongConcreteCb", "PassSelfCb", "PassWrongPrivCb", "PassWrongGInt", "PassWrongEmbeddedAnon", "PassWrongEmbIfaceNext"} {
		_, err := e.Run(context.Background(), "../testdata/hostifacebound", fn)
		if err == nil || !strings.Contains(err.Error(), "cannot use") {
			t.Fatalf("%s should reject the wrong instantiated type, got %v", fn, err)
		}
	}

	// a known open false-accept (see TODO): composite type arguments
	// embedding interfaces escape the exact comparison. Flip this into
	// the rejection list above when the spelling covers them.
	if _, err := e.Run(context.Background(), "../testdata/hostifacebound", "PassKnownBadGSliceIface"); err != nil {
		t.Fatalf("the documented false-accept changed behavior: %v", err)
	}
}
