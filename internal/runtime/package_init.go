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

// Join is s for code that takes part in p's initializer from now on.
func (s *InitScope) Join(p *Package) *InitScope {
	if s.Has(p) {
		return s
	}
	return &InitScope{pkg: p, parent: s.Active()}
}

// InitCaller is the code asking for a package: the scope it runs in, and
// how its goroutine waits for a package that another one initializes. Wait
// returns true when done is closed, or false to go on with p as far as it is
// initialized. A nil Wait blocks until done is closed, and the zero
// InitCaller is code outside initialization.
type InitCaller struct {
	Scope *InitScope
	Wait  func(p *Package, done <-chan struct{}) bool
}

func (c InitCaller) wait(p *Package, done <-chan struct{}) bool {
	if c.Wait == nil {
		<-done
		return true
	}
	return c.Wait(p, done)
}

// InitCallerOf is what vc says about itself, or the zero InitCaller.
func InitCallerOf(vc any) InitCaller {
	if b, ok := vc.(interface{ InitCaller() InitCaller }); ok {
		return b.InitCaller()
	}
	return InitCaller{}
}

// InitCallerFor is p's running initializer. Only code called by that
// initializer may ask.
func InitCallerFor(p *Package) InitCaller { return p.initCaller }

// SetInitGoroutine records the goroutine that runs p's initializer, by the
// id the interpreter uses for it.
func SetInitGoroutine(p *Package, gid int64) { p.initGid.Store(gid) }

// InitGoroutine is what [SetInitGoroutine] recorded, or 0 before that.
func InitGoroutine(p *Package) int64 { return p.initGid.Load() }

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
	for ; s != nil; s = s.parent {
		if Imports(p, s.pkg) {
			return true
		}
	}
	return false
}

// Imports reports whether p imports target, directly or through other
// packages, as far as those imports are loaded. It loads nothing.
func Imports(p, target *Package) bool {
	seen := map[*Package]bool{}
	var imports func(p *Package) bool
	imports = func(p *Package) bool {
		// A ref can lead to a package that another goroutine is still
		// indexing, which writes its Imports.
		if seen[p] || !IndexReady(p) {
			return false
		}
		seen[p] = true
		for _, refs := range p.Imports {
			for _, ref := range refs {
				if ref.Path == target.Path {
					return true
				}
				if q, ok := PeekImport(ref); ok && (q == target || imports(q)) {
					return true
				}
			}
		}
		return false
	}
	return imports(p)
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
