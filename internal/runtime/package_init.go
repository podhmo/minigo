package runtime

import (
	"sync"

	"github.com/podhmo/minigo/internal/execution"
)

// InitScope names the packages whose initializers the running code is part
// of, innermost first. The initializer of a package runs in the package's
// scope, and a goroutine it starts inherits that scope: such code sees the
// package as far as it is initialized, while any other goroutine waits for
// the initializer to end. A nil *InitScope is code outside initialization.
type InitScope struct {
	pkg    *Package
	parent *InitScope
}

// Has reports whether s includes p.
func (s *InitScope) Has(p *Package) bool {
	for ; s != nil; s = s.parent {
		if s.pkg == p {
			return true
		}
	}
	return false
}

// Active is s without its leading packages that are no longer being
// initialized. A goroutine that outlives an initializer then does not
// retain the scope it started in.
func (s *InitScope) Active() *InitScope {
	for s != nil && s.pkg.State() != Initializing {
		s = s.parent
	}
	return s
}

// InitScopeBearer is a caller that knows the scope it runs in.
type InitScopeBearer interface {
	InitScope() *InitScope
}

// InitScopeOf is vc's scope, or nil when vc does not carry one.
func InitScopeOf(vc any) *InitScope {
	if b, ok := vc.(InitScopeBearer); ok {
		return b.InitScope()
	}
	return nil
}

// InitScopeFor is the scope p's initializer runs in. Only code called by
// that initializer may ask.
func InitScopeFor(p *Package) *InitScope { return p.initScope }

// initializingHere reports whether code in scope, or on the calling
// goroutine, is part of p's running initializer.
func (p *Package) initializingHere(scope *InitScope) bool {
	return p.State() == Initializing &&
		(scope.Has(p) || p.initOwner.Load() == execution.GoroutineID())
}

// importedBy reports whether p imports a package of s, as far as the
// imports of p are loaded. Go initializes those packages before p, so their
// initializers cannot expect p to be ready: they reach it only through a
// value p handed out, such as an entry in a registry, while p is still
// being initialized. Waiting for p there could keep p waiting in turn.
func (s *InitScope) importedBy(p *Package) bool {
	seen := map[*Package]bool{}
	var imports func(p *Package) bool
	imports = func(p *Package) bool {
		if seen[p] {
			return false
		}
		seen[p] = true
		for _, refs := range p.Imports {
			for _, ref := range refs {
				if q, ok := PeekImport(ref); ok && (s.Has(q) || imports(q)) {
					return true
				}
				for t := s; t != nil; t = t.parent {
					if ref.Path == t.pkg.Path {
						return true
					}
				}
			}
		}
		return false
	}
	return s != nil && imports(p)
}

// initWaits records which initializers wait for which packages. Waits
// follow the imports (see [InitScope.importedBy]) and cannot form a cycle,
// except through imports that are not loaded yet or an import cycle, which
// minigo tolerates. spec/initwait.qnt models these rules.
var initWaits = struct {
	sync.Mutex
	// waiting package -> awaited package -> number of waits
	edges map[*Package]map[*Package]int
}{edges: map[*Package]map[*Package]int{}}

// beginInitWait records that the initializers in scope wait for p, until
// the returned func runs. It reports false, recording nothing, when p's own
// initializer waits for one of them: waiting would never end, so the caller
// has to go on with p as far as it is initialized, like an initializer that
// comes back to its own package. The same holds when p imports one of them.
func beginInitWait(scope *InitScope, p *Package) (end func(), ok bool) {
	scope = scope.Active()
	if scope == nil {
		return func() {}, true
	}
	if p.State() == Initializing && scope.importedBy(p) {
		return nil, false
	}
	initWaits.Lock()
	defer initWaits.Unlock()
	seen := map[*Package]bool{}
	var reaches func(q *Package) bool
	reaches = func(q *Package) bool {
		if scope.Has(q) {
			return true
		}
		if seen[q] {
			return false
		}
		seen[q] = true
		for next := range initWaits.edges[q] {
			if reaches(next) {
				return true
			}
		}
		return false
	}
	if reaches(p) {
		return nil, false
	}
	for s := scope; s != nil; s = s.parent {
		if initWaits.edges[s.pkg] == nil {
			initWaits.edges[s.pkg] = map[*Package]int{}
		}
		initWaits.edges[s.pkg][p]++
	}
	return func() {
		initWaits.Lock()
		defer initWaits.Unlock()
		for s := scope; s != nil; s = s.parent {
			out := initWaits.edges[s.pkg]
			if out[p]--; out[p] == 0 {
				delete(out, p)
			}
			if len(out) == 0 {
				delete(initWaits.edges, s.pkg)
			}
		}
	}, true
}
