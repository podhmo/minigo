package filepath

import (
	"path/filepath"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
)

// relativizeGlobMatches keeps relative pattern results relative to the
// virtual cwd. Exact matches can preserve meaningful symlink/../ spelling;
// wildcard matches are already lexically joined by the host glob, so fall
// back to filepath.Rel when the spelled prefix is absent.
func relativizeGlobMatches(env intbind.Env, matches []string) {
	for i, p := range matches {
		if rel, ok := pathspelling.Rel(env.Cwd(), p); ok {
			matches[i] = rel
			continue
		}
		if rel, err := filepath.Rel(env.Cwd(), p); err == nil {
			matches[i] = rel
		}
	}
}
