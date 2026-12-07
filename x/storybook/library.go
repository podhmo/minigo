package storybook

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// LibraryEntry is one named book in a Library. Name is the URL and
// selection namespace; use ASCII letters, digits, '.', '_' or '-' so the
// namespace stays a single unambiguous path segment. Book keeps its own
// Dir, build tags, source modes, Setup hook, and render boundary.
type LibraryEntry struct {
	Name string
	Book *Book
}

// LibraryStory is one discovered story together with its book namespace.
type LibraryStory struct {
	Story
	Book string
}

// Key is the story identity the unified index uses in ?s=. The slash is
// part of the key syntax, not a path separator owned by the story name.
func (s LibraryStory) Key() string {
	return s.Book + "/" + s.Name
}

// Library composes independent books behind one browsing index. It does
// not merge their engines: every story render still delegates to the
// Book that owns it, so Setup hooks and package interpretation stay
// independent. The unified chrome uses /books/<book>/story/<story> and
// /books/<book>/grid/<group>; / is the cross-book index.
//
// Static assets are inherently shared-origin resources. Each book's
// assets are available under /books/<book>/static/, while /static/
// answers with the first matching file in entry order because stories
// commonly link the application-wide absolute path. If two books need
// different bytes at the same /static/ path, one origin cannot represent
// both interpretations; keep that collision outside Library or unify the
// assets explicitly. Fallback, when non-nil, is likewise one shared
// catch-all for requests outside the storybook chrome, not a per-book
// application mount.
//
// Library currently serves the live chrome only. Export does not yet
// have a multi-book snapshot layout.
type Library struct {
	Entries []LibraryEntry

	// Fallback, when non-nil, answers requests the library chrome does
	// not claim. It is shared by the whole library; per-book application
	// routes belong to the consumer's outer mux.
	Fallback http.Handler

	reload *broadcaster // non-nil once Watch is running; nil means off
}

func validLibraryName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func (l *Library) validate() error {
	if len(l.Entries) == 0 {
		return errors.New("library has no books")
	}
	seen := map[string]bool{}
	for _, e := range l.Entries {
		if !validLibraryName(e.Name) {
			return fmt.Errorf("library book name %q: use ASCII letters, digits, '.', '_' or '-'", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("library book name %q is duplicated", e.Name)
		}
		seen[e.Name] = true
		if e.Book == nil {
			return fmt.Errorf("library book %q is nil", e.Name)
		}
	}
	return nil
}

func (l *Library) entry(name string) (LibraryEntry, bool) {
	for _, e := range l.Entries {
		if e.Name == name {
			return e, true
		}
	}
	return LibraryEntry{}, false
}

// Stories discovers every book's stories. A discovery failure in one
// book does not discard the other books: the partial result is returned
// together with an error naming the failed book.
func (l *Library) Stories() ([]LibraryStory, error) {
	if err := l.validate(); err != nil {
		return nil, err
	}
	var out []LibraryStory
	var errs []error
	for _, e := range l.Entries {
		stories, err := e.Book.Stories()
		for _, s := range stories {
			out = append(out, LibraryStory{Story: s, Book: e.Name})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name, err))
		}
	}
	return out, errors.Join(errs...)
}

// Excluded discovers story-prefixed funcs excluded by each book's build
// tag, namespaced the same way as Stories.
func (l *Library) Excluded() ([]LibraryStory, error) {
	if err := l.validate(); err != nil {
		return nil, err
	}
	var out []LibraryStory
	var errs []error
	for _, e := range l.Entries {
		excluded, err := e.Book.Excluded()
		for _, s := range excluded {
			out = append(out, LibraryStory{Story: s, Book: e.Name})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name, err))
		}
	}
	return out, errors.Join(errs...)
}

func (l *Library) title() string {
	names := make([]string, 0, len(l.Entries))
	for _, e := range l.Entries {
		names = append(names, e.Name)
	}
	return "library: " + strings.Join(names, ", ")
}
