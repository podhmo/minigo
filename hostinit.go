package minigo

import (
	"context"
	"crypto"

	"github.com/podhmo/minigo/internal/runtime"
)

// hostHashes is what the init function of a bound hash package registers
// with package crypto. A bound package has no init function to run, and
// package crypto itself is interpreted.
var hostHashes = map[string]map[crypto.Hash]string{
	"crypto/md5":    {crypto.MD5: "New"},
	"crypto/sha1":   {crypto.SHA1: "New"},
	"crypto/sha256": {crypto.SHA224: "New224", crypto.SHA256: "New"},
	"crypto/sha512": {crypto.SHA384: "New384", crypto.SHA512: "New", crypto.SHA512_224: "New512_224", crypto.SHA512_256: "New512_256"},
}

// registerHostHashes does what importing those packages does in Go, once p
// has been initialized: when p is package crypto, for each package loaded so
// far; otherwise for the imports of p, if package crypto is in use already.
func (e *Engine) registerHostHashes(p *runtime.Package) error {
	var importers []*runtime.Package
	reg := p
	if p.Path == "crypto" {
		importers = e.loadedPackages()
	} else {
		e.mu.Lock()
		reg = e.pkgs["crypto"]
		e.mu.Unlock()
		if reg == nil {
			return nil
		}
		importers = []*runtime.Package{p}
	}
	var hashes *runtime.Slice
	if c := reg.Globals.CellOf("hashes"); c != nil {
		hashes, _ = c.Elem.(*runtime.Slice)
	}
	if hashes == nil {
		return nil // not initialized yet: its own turn comes
	}
	for path, news := range hostHashes {
		if !e.registered(path) || !importedBy(importers, path) {
			continue
		}
		pkg, err := e.Package(context.Background(), path)
		if err != nil {
			return err
		}
		for h, name := range news {
			if fn, ok := pkg.Globals.Get(name); ok {
				hashes.SetElem(int64(h), fn)
			}
		}
	}
	return nil
}

// loadedPackages is every source package the engine has loaded.
func (e *Engine) loadedPackages() []*runtime.Package {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*runtime.Package
	for _, m := range []map[string]*runtime.Package{e.pkgs, e.byDir, e.files} {
		for _, p := range m {
			out = append(out, p)
		}
	}
	return out
}

// importedBy reports whether one of pkgs imports path.
func importedBy(pkgs []*runtime.Package, path string) bool {
	for _, p := range pkgs {
		for _, refs := range p.Imports {
			for _, ref := range refs {
				if ref.Path == path {
					return true
				}
			}
		}
	}
	return false
}
