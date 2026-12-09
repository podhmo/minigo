// Package namesuggest computes close-name candidates for resolution
// errors. It runs only on error paths; normal name resolution does not
// pay for candidate collection or edit-distance computation.
package namesuggest

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Collector deduplicates candidate names while preserving first-seen
// order. The final ordering is lexical because every accepted candidate
// has the same distance (one edit).
type Collector struct {
	seen  map[string]bool
	names []string
}

// Add records name as a possible candidate. Implementation-internal
// spellings never name user-visible symbols, so they are ignored.
func (c *Collector) Add(name string) {
	if name == "" || strings.HasPrefix(name, "$") || strings.HasPrefix(name, ".imp:") || strings.HasPrefix(name, "__") {
		return
	}
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	if c.seen[name] {
		return
	}
	c.seen[name] = true
	c.names = append(c.names, name)
}

// AddAll records every name in names.
func (c *Collector) AddAll(names []string) {
	for _, name := range names {
		c.Add(name)
	}
}

// AddKeys records every key in names. It keeps the collector independent
// of the package-index representation while avoiding repeated map loops
// at call sites.
func AddKeys[V any](c *Collector, names map[string]V) {
	AddKeysWhere(c, names, nil)
}

// AddKeysWhere is AddKeys with a visibility predicate; a nil predicate
// keeps every key.
func AddKeysWhere[V any](c *Collector, names map[string]V, keep func(string) bool) {
	for name := range names {
		if keep == nil || keep(name) {
			c.Add(name)
		}
	}
}

// Candidates returns up to three collected names at optimal string
// alignment distance 1 from missing. A positive minRunes suppresses
// suggestions for very short misspellings, where one edit is often not a
// typo correction but an unrelated short identifier.
func (c *Collector) Candidates(missing string, minRunes int) []string {
	if minRunes > 0 && utf8.RuneCountInString(missing) < minRunes {
		return nil
	}
	var out []string
	for _, name := range c.names {
		if osaDistance(missing, name) == 1 {
			out = append(out, name)
		}
	}
	return sortedCap(out)
}

// Merge combines already-filtered candidate groups, deduplicates them,
// sorts them lexically, and applies the same three-candidate cap.
func Merge(groups ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range groups {
		for _, name := range group {
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return sortedCap(out)
}

func sortedCap(out []string) []string {
	sort.Strings(out)
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// Suffix renders candidates as the standard close-name hint appended to
// an undefined-name error.
func Suffix(candidates []string) string {
	switch len(candidates) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf(" (did you mean `%s`?)", candidates[0])
	case 2:
		return fmt.Sprintf(" (did you mean `%s` or `%s`?)", candidates[0], candidates[1])
	default:
		return fmt.Sprintf(" (did you mean one of `%s`, `%s`, or `%s`?)", candidates[0], candidates[1], candidates[2])
	}
}

// osaDistance is the optimal string alignment edit distance: insertion,
// deletion, substitution, and adjacent transposition each cost one. It
// operates on runes because identifiers are user-facing text.
func osaDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prevprev := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prevprev[j-2]+1)
			}
		}
		copy(prevprev, prev)
		copy(prev, cur)
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	return min(min(a, b), c)
}
