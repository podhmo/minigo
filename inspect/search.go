package inspect

import (
	"sync"

	"github.com/podhmo/minigo/internal/navigate"
	"github.com/podhmo/minigo/resolve"
)

// Search answers questions about a whole module: where a symbol is used,
// and which types implement an interface. It reads syntax only, tests
// included, so it also works on code that does not compile. A script gets
// one from [SearchIn], a host from [NewSearch].
//
// A symbol is spelled import/path.Name, import/path.Type.Member or
// ./dir.Name. Inside the module, Name and Type.Member alone work as long
// as they name one symbol. (*Type).Member is read as Type.Member.
//
// A Search remembers the files it read: create a new one after they
// changed. It is safe for concurrent use.
type Search struct {
	mu  sync.Mutex
	nav *navigate.Navigator
}

// Results of a [Search].
type (
	// Refs is the answer of [Search.Refs]. Refs holds the direct uses, Via
	// the calls that may reach a method through an interface, and Undecided
	// the places that spell the name but could not be resolved. Alike are
	// other methods with the same name and signature, whose uses the rest
	// does not, or not fully, cover.
	Refs = navigate.Refs
	// Ref is one place in the source: File, Line, Column, the enclosing
	// declaration In, whether it is in a Test file, and the line's Text.
	// Interface is set for a call through one, Reason when undecided.
	Ref = navigate.Ref
	// Impls is the answer of [Search.Impl], as Types and Undecided.
	Impls = navigate.Impls
	// Impl is a type that implements the interface: its Symbol, Signature,
	// File, Line and Column, and whether only a Pointer to it does. Reason
	// is set when undecided.
	Impl = navigate.Impl
)

// NewSearch is [SearchIn] for Go code. The files of a package are selected
// by cfg, whose AllowedRoots also limit what the search may read.
func NewSearch(dir string, cfg resolve.BuildConfig) (*Search, error) {
	nav, err := navigate.New(dir, cfg)
	if err != nil {
		return nil, err
	}
	return &Search{nav: nav}, nil
}

// Refs finds the uses of a symbol of the module or of a dependency. It
// leaves out the declaration itself.
func (s *Search) Refs(symbol string) (*Refs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nav.Refs(symbol, 0)
}

// Impl finds the types of the module, interfaces included, that implement
// an interface of the module or of a dependency. Types declared inside a
// function are not searched, and the constraints of generic types are not
// checked.
func (s *Search) Impl(symbol string) (*Impls, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nav.Impl(symbol, 0)
}

// Notes tells what the answers so far leave out: nested modules, files
// that build constraints exclude, and files with syntax errors.
func (s *Search) Notes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nav.Notes()
}
