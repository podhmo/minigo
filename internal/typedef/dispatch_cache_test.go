package typedef

import (
	"go/ast"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

// Interned method sets are type metadata, but the REPL can graft a
// method onto a live typedef. The shared epoch must make the next walk
// see that edit instead of replaying the old metadata.
func TestMethodWalkCacheFollowsMethodSetEpoch(t *testing.T) {
	td := &runtime.TypeDef{
		Name: "main.T",
		Kind: runtime.KindStruct,
		Methods: map[string]*runtime.Function{
			"M": {Name: "T.M"},
		},
	}
	r := New(Deps{})
	if ms := r.MethodWalkU(td, false, map[walkKey]bool{}); !ms.Names["M"] {
		t.Fatalf("initial method missing: %v", ms.Names)
	}
	td.Methods["N"] = &runtime.Function{Name: "T.N"}
	runtime.MethodSetsChanged()
	if ms := r.MethodWalkU(td, false, map[walkKey]bool{}); !ms.Names["N"] {
		t.Fatalf("grafted method missing after epoch change: %v", ms.Names)
	}
}

// Value and pointer method sets are separate metadata entries: a
// pointer-receiver method appears only in the pointer walk.
func TestMethodWalkCacheSeparatesPointerMode(t *testing.T) {
	td := &runtime.TypeDef{
		Name: "main.T",
		Kind: runtime.KindStruct,
		Methods: map[string]*runtime.Function{
			"M": {Name: "T.M", PtrRecv: true},
		},
	}
	r := New(Deps{})
	if ms := r.MethodWalkU(td, false, map[walkKey]bool{}); ms.Names["M"] {
		t.Fatalf("value method set contains the pointer receiver: %v", ms.Names)
	}
	if ms := r.MethodWalkU(td, true, map[walkKey]bool{}); !ms.Names["M"] {
		t.Fatalf("pointer method set lost the pointer receiver: %v", ms.Names)
	}
}

// An interface embed that cannot resolve yet yields a partial requirement
// set without setting MethodSet.Unsure. That partial set must not be
// interned: when the same resolution context later can name the embed,
// the walk has to see its requirement.
func TestMethodWalkCacheSkipsIncompleteInterfaceEmbed(t *testing.T) {
	missing := &runtime.TypeDef{
		Name:  "main.Missing",
		Kind:  runtime.KindInterface,
		MReqs: []string{"M"},
	}
	td := &runtime.TypeDef{
		Name:       "main.I",
		Kind:       runtime.KindInterface,
		IEmbeds:    []ast.Expr{ast.NewIdent("Missing")},
		LocalTypes: map[string]*runtime.TypeDef{},
	}
	r := New(Deps{Builtins: runtime.NewEnv()})
	if ms := r.MethodWalkU(td, false, map[walkKey]bool{}); ms.Names["M"] {
		t.Fatalf("unresolved embed contributed a requirement: %v", ms.Names)
	}
	td.LocalTypes["Missing"] = missing
	if ms := r.MethodWalkU(td, false, map[walkKey]bool{}); !ms.Names["M"] {
		t.Fatalf("resolved embed still missing after the partial walk: %v", ms.Names)
	}
}
