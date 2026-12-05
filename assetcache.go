package minigo

import (
	"go/token"

	"github.com/podhmo/minigo/internal/source"
)

// AssetCache holds the source-derived assets an engine builds while
// loading packages: the FileSet, parsed files and package indexes.
// Sessions forked with [Engine.NewSession] already share their parent's;
// [WithAssetCache] lets independent engines share one too, so a host
// (or a test suite) that creates many engines over the same sources —
// GOROOT packages above all — parses and indexes each file once.
//
// Sharing is as safe as between sessions: cached files revalidate
// against disk by content hash, indexes are keyed by the exact parsed
// file set, and no package or execution state lives here. The FileSet
// only grows, so share a cache among engines that load mostly the same
// sources, not across an unbounded stream of unrelated ones.
type AssetCache struct {
	fset    *token.FileSet
	pcache  *source.ParseCache
	ixcache *source.IndexCache
}

// NewAssetCache returns an empty cache for [WithAssetCache].
func NewAssetCache() *AssetCache {
	return &AssetCache{
		fset:    token.NewFileSet(),
		pcache:  source.NewParseCache(),
		ixcache: source.NewIndexCache(),
	}
}

// WithAssetCache makes the engine load sources through c, sharing parsed
// files and package indexes with every other engine built with c.
func WithAssetCache(c *AssetCache) Option {
	return func(e *Engine) {
		e.fset = c.fset
		e.pcache = c.pcache
		e.ixcache = c.ixcache
	}
}
