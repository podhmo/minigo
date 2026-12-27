package navigate

import (
	"cmp"
	pathpkg "path"
	"slices"
	"strings"
)

// Union answers the searches of several Navigators as one. They must differ
// in build tags only: files that no single build has together, such as those
// for story and !story, are then all covered. Each place is reported once.
type Union []*Navigator

// place identifies a declaration or a use across builds.
type place struct {
	file         string
	line, column int
}

func (p place) compare(q place) int {
	return cmp.Or(
		cmp.Compare(pathpkg.Dir(p.file), pathpkg.Dir(q.file)),
		cmp.Compare(p.file, q.file),
		cmp.Compare(p.line, q.line),
		cmp.Compare(p.column, q.column),
	)
}

func (r *Ref) place() place  { return place{r.File, r.Line, r.Column} }
func (d *Decl) place() place { return place{d.File, d.Line, d.Column} }

// merge sorts the places of all builds. It keeps the first of those that are
// the same, and none that is in seen, to which it adds the rest.
func merge[T interface{ place() place }](seen map[place]bool, all []T) []T {
	slices.SortStableFunc(all, func(a, b T) int { return a.place().compare(b.place()) })
	return slices.DeleteFunc(all, func(x T) bool {
		dup := seen[x.place()]
		seen[x.place()] = true
		return dup
	})
}

func cut[T any](all []T, limit int) []T {
	if limit > 0 && len(all) > limit {
		return all[:limit]
	}
	return all
}

// declaring returns the Navigators whose find knows symbol, and the
// declarations they give for it, which all have the same Symbol. The builds that lack it are left out. A symbol that means one thing here
// and another there is ambiguous, as it is within one build.
func (u Union) declaring(symbol string, find func(*Navigator) ([]*Decl, error)) (in Union, found []*Decl, err error) {
	var failed error
	ambiguous := false
	for _, n := range u {
		ds, err := find(n)
		if e, ok := err.(*AmbiguousError); ok {
			ambiguous = true
			found = append(found, e.Candidates...)
			continue
		}
		if err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		in, found = append(in, n), append(found, ds...)
	}
	if len(found) == 0 {
		return nil, nil, failed
	}
	found = merge(map[place]bool{}, found)
	if ambiguous || slices.ContainsFunc(found, func(d *Decl) bool { return d.Symbol != found[0].Symbol }) {
		return nil, nil, &AmbiguousError{Symbol: symbol, Candidates: found}
	}
	return in, found, nil
}

// searched is [Navigator.searched] over all builds: those that know symbol,
// and its full spelling.
func (u Union) searched(symbol string) (in Union, full string, err error) {
	in, found, err := u.declaring(symbol, func(n *Navigator) ([]*Decl, error) {
		d, err := n.searched(symbol)
		return []*Decl{d}, err
	})
	if err != nil {
		return nil, "", err
	}
	return in, found[0].Symbol, nil
}

// Def is [Navigator.Def] over all builds: a symbol that files for different
// builds declare has a declaration for each.
func (u Union) Def(symbol string) ([]*Decl, error) {
	if len(u) == 1 {
		return u[0].Def(symbol)
	}
	_, ds, err := u.declaring(symbol, func(n *Navigator) ([]*Decl, error) { return n.Def(symbol) })
	return ds, err
}

// Refs is [Navigator.Refs] over all builds. A place that is a reference in
// one build and a call through an interface, or undecided, in another counts
// as the reference.
func (u Union) Refs(symbol string, limit int) (*Refs, error) {
	if len(u) == 1 {
		return u[0].Refs(symbol, limit)
	}
	in, full, err := u.searched(symbol)
	if err != nil {
		return nil, err
	}
	out := &Refs{Symbol: full, Refs: []*Ref{}}
	for _, n := range in {
		r, err := n.Refs(symbol, 0)
		if err != nil {
			return nil, err
		}
		out.Refs = append(out.Refs, r.Refs...)
		out.Via = append(out.Via, r.Via...)
		out.Undecided = append(out.Undecided, r.Undecided...)
		out.Alike = append(out.Alike, r.Alike...)
	}
	seen := map[place]bool{}
	out.Refs = merge(seen, out.Refs)
	out.Via = merge(seen, out.Via)
	out.Undecided = merge(seen, out.Undecided)
	out.Alike = merge(map[place]bool{}, out.Alike)
	out.Total, out.ViaTotal = len(out.Refs), len(out.Via)
	out.Refs, out.Via = cut(out.Refs, limit), cut(out.Via, limit)
	return out, nil
}

// Impl is [Navigator.Impl] over all builds: a type counts when it implements
// the interface in one of them. A build where the symbol is no interface to
// search for is left out with a note, unless all are.
func (u Union) Impl(symbol string, limit int) (*Impls, error) {
	if len(u) == 1 {
		return u[0].Impl(symbol, limit)
	}
	in, full, err := u.searched(symbol)
	if err != nil {
		return nil, err
	}
	out := &Impls{Symbol: full, Types: []*Impl{}}
	var failed []error
	for _, n := range in {
		r, err := n.Impl(symbol, 0)
		if _, ok := err.(*targetError); ok {
			if failed = append(failed, err); len(failed) == len(in) {
				return nil, failed[0]
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		out.Types = append(out.Types, r.Types...)
		out.Undecided = append(out.Undecided, r.Undecided...)
	}
	for _, err := range failed {
		in[0].notef("one build is left out: %v", err)
	}
	// Where only a pointer implements it in some build, say so.
	slices.SortStableFunc(out.Types, func(a, b *Impl) int {
		switch {
		case a.Pointer == b.Pointer:
			return 0
		case a.Pointer:
			return -1
		}
		return 1
	})
	seen := map[place]bool{}
	out.Types = merge(seen, out.Types)
	out.Undecided = merge(seen, out.Undecided)
	out.Total = len(out.Types)
	out.Types = cut(out.Types, limit)
	return out, nil
}

// Symbols is [Navigator.Symbols] over all builds.
func (u Union) Symbols(text string, limit int) (ds []*Decl, total int, err error) {
	if len(u) == 1 {
		return u[0].Symbols(text, limit)
	}
	for _, n := range u {
		got, _, err := n.Symbols(text, 0)
		if err != nil {
			return nil, 0, err
		}
		ds = append(ds, got...)
	}
	ds = merge(map[place]bool{}, ds)
	text = strings.ToLower(text)
	slices.SortStableFunc(ds, func(a, b *Decl) int { return cmp.Compare(a.rank(text), b.rank(text)) })
	return cut(ds, limit), len(ds), nil
}

// Notes is [Navigator.Notes] over all builds. A file counts as excluded when
// none of them read it.
func (u Union) Notes() []string {
	var notes, excluded []string
	read := map[string]bool{}
	for _, n := range u {
		for _, s := range n.notes {
			if !slices.Contains(notes, s) {
				notes = append(notes, s)
			}
		}
		excluded = append(excluded, n.excluded...)
		for _, ps := range n.dirs {
			for _, p := range ps {
				for _, f := range p.files {
					read[f.rel] = true
				}
			}
		}
	}
	if len(u) > 1 {
		slices.Sort(excluded)
		excluded = slices.DeleteFunc(slices.Compact(excluded), func(name string) bool { return read[name] })
	}
	if len(excluded) > 0 {
		notes = append(notes, u[0].excludedNote(excluded))
	}
	return notes
}
