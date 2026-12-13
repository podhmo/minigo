package storybook

import (
	"slices"
	"strings"
)

// lane is one collapsible book section in a multi-book index. A
// single-book index uses one anonymous lane so the flat list keeps its
// existing appearance while both modes share the same template shape.
type lane struct {
	Key        string
	Name       string
	Count      int
	Visible    int
	Hidden     bool
	Categories []category
}

// category is one collapsible navigation section inside a lane. An
// anonymous category means the book declares no //storybook:category
// markers; it renders flat so uncategorized books keep their existing
// appearance. In a mixed book the anonymous category is displayed as
// "other" and sorted last.
type category struct {
	Key     string
	Name    string
	Count   int
	Visible int
	Hidden  bool
	Groups  []group
}

func lanesFromEntries(entries []entry) []lane {
	byBook := map[string][]entry{}
	var books []string
	for _, e := range entries {
		if _, ok := byBook[e.Book]; !ok {
			books = append(books, e.Book)
		}
		byBook[e.Book] = append(byBook[e.Book], e)
	}
	slices.Sort(books)

	lanes := make([]lane, 0, len(books))
	for _, book := range books {
		l := lane{Key: book, Name: book}
		byCategory := map[string][]entry{}
		var keys []string
		for _, e := range byBook[book] {
			if _, ok := byCategory[e.Category]; !ok {
				keys = append(keys, e.Category)
			}
			byCategory[e.Category] = append(byCategory[e.Category], e)
			l.Count++
		}
		slices.SortFunc(keys, func(x, y string) int {
			// Named categories come first in lexical order; the anonymous
			// bucket becomes "other" below when categories are mixed.
			if x == "" && y != "" {
				return 1
			}
			if x != "" && y == "" {
				return -1
			}
			return strings.Compare(x, y)
		})
		for _, key := range keys {
			catEntries := byCategory[key]
			name := key
			if key == "" && len(keys) > 1 {
				name = "other"
			}
			c := category{Key: key, Name: name, Count: len(catEntries), Groups: groupEntries(catEntries)}
			for gi := range c.Groups {
				visible := false
				for _, e := range c.Groups[gi].Entries {
					if !e.Hidden {
						visible = true
						break
					}
				}
				c.Groups[gi].Hidden = !visible
			}
			catVisible := false
			for _, g := range c.Groups {
				c.Visible += g.Visible
				if !g.Hidden {
					catVisible = true
				}
			}
			c.Hidden = !catVisible
			l.Visible += c.Visible
			l.Categories = append(l.Categories, c)
		}
		visible := false
		for _, c := range l.Categories {
			if !c.Hidden {
				visible = true
				break
			}
		}
		l.Hidden = !visible
		lanes = append(lanes, l)
	}
	return lanes
}
