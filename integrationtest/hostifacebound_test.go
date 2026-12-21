package integrationtest

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/integrationtest/hostseqiface"
	"github.com/podhmo/minigo/internal/runtime"
)

// Issue #1585: a host concrete value must satisfy an interpreted
// interface whose method set mentions a generic defined func type
// (iter.Seq[Node]); a different instantiated element type still rejects.
func TestHostConcreteSatisfiesInterpretedGenericIface(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/host", map[string]runtime.Value{
		"NewParagraph": &runtime.GoValue{V: func() *hostseqiface.Paragraph { return &hostseqiface.Paragraph{} }},
		"NewWrong":     &runtime.GoValue{V: func() *hostseqiface.Wrong { return &hostseqiface.Wrong{} }},
	})

	got := run(t, e, "../testdata/hostifacebound", "Pass")
	if diff := cmp.Diff("ok", got); diff != "" {
		t.Fatalf("Pass mismatch (-want +got):\n%s", diff)
	}

	_, err := e.Run(context.Background(), "../testdata/hostifacebound", "PassWrong")
	if err == nil || !strings.Contains(err.Error(), "cannot use") {
		t.Fatalf("PassWrong should reject iter.Seq[int] as iter.Seq[Node], got %v", err)
	}
}
