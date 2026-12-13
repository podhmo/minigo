package storybook

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// entry is one row of the index page.
type entry struct {
	Story
	Key      string // selection identity: Name in one book, <book>/<name> in a library
	Book     string // owning Library entry; empty in a single-book index
	GroupKey string // grid selection identity corresponding to Group
	Href     string // where the row's anchor points (serve: ?s=, export: Name.html)
	Src      string // what the preview iframe loads (serve: /story/, export: Name.html); "" when it cannot be framed
	Grid     string // this story's variants grid, for the toolbar's grid action
	Hay      string // lowercased haystack the filter matches: name + doc + group
	Target   string // "story" in the static export, "_blank" for served http stories
	Blurb    string // Doc with the redundant story-name prefix dropped
	Hidden   bool   // a non-match under ?q=: rendered but hidden so JS can restore it
	Err      string
}

// haystack is the searchable text carried on each row's data-haystack
// attribute; the server-side and live filters match it token by token.
func haystack(s Story) string {
	return strings.ToLower(s.Name + " " + s.Doc + " " + s.Group + " " + s.Category)
}

// blurb is the doc line without its redundant "StoryXxx renders ..."
// prefix — the row already shows the name, so repeating it only adds
// noise to the list.
func blurb(s Story) string {
	rest, ok := strings.CutPrefix(s.Doc, s.Name)
	if !ok {
		return s.Doc
	}
	return strings.TrimLeft(rest, " \t:—-")
}

// group is one render function's set of stories in the index. In a
// library the same render-function name can occur in two books, so Key
// is the selection identity while Name is only the display label.
// Ungrouped single-book entries (handler stories) sit in the trailing
// group with an empty Name and no grid view: they are not variants of
// one template.
type group struct {
	Key     string // grid selection identity; empty for a heading without a grid
	Book    string // owning Library entry; empty in a single-book index
	Name    string
	Href    string // where the grid pill points (serve: ?g=, export: grid_X.html)
	Src     string // the grid document itself (serve: /grid/, export: grid_X.html)
	Target  string
	Hidden  bool // every entry filtered out under ?q=
	Visible int  // entries not hidden by the server-rendered filter/mode
	Entries []entry
}

// groupKey is the identity ?g= uses. Plain books key a grid by its
// render function. A library prefixes the book so identically named
// groups stay distinct; book entries without a render-function group get
// a heading-only bucket, so the sidebar remains grouped by book.
func groupKey(e entry) string {
	if e.Book == "" {
		return e.Group
	}
	if e.Group == "" {
		return e.Book
	}
	return e.Book + "/" + e.Group
}

// groupEntries buckets entries by groupKey, ordered by key; ungrouped
// single-book entries keep their place in a trailing unnamed group.
func groupEntries(entries []entry) []group {
	var order []string
	byKey := map[string]*group{}
	var rest []entry
	for _, e := range entries {
		if e.Group == "" && e.Book == "" {
			rest = append(rest, e)
			continue
		}
		key := groupKey(e)
		g, ok := byKey[key]
		if !ok {
			name := e.Group
			gridKey := key
			if e.Book != "" {
				name = e.Book
				if e.Group != "" {
					name += " / " + e.Group
				} else {
					gridKey = ""
				}
			}
			g = &group{Key: gridKey, Book: e.Book, Name: name}
			byKey[key] = g
			order = append(order, key)
		}
		if !e.Hidden {
			g.Visible++
		}
		g.Entries = append(g.Entries, e)
	}
	slices.Sort(order)
	groups := make([]group, 0, len(order)+1)
	for _, n := range order {
		groups = append(groups, *byKey[n])
	}
	if len(rest) > 0 {
		visible := 0
		for _, e := range rest {
			if !e.Hidden {
				visible++
			}
		}
		groups = append(groups, group{Visible: visible, Entries: rest})
	}
	return groups
}

// gridRows filters a group's entries down to what the grid can frame:
// handler stories replay their app's real response headers, which can
// deny framing, so they stay index links only.
func gridRows(g group) []entry {
	var rows []entry
	for _, e := range g.Entries {
		if !e.IsHTTP() {
			rows = append(rows, e)
		}
	}
	return rows
}

// indexItem is one story in a served index. Key defaults to Name in a
// single book; Library prefixes the entry name so collisions across
// books remain selectable. Book is empty in a single-book index.
type indexItem struct {
	Story
	Key  string
	Book string
}

// indexLinks builds the document URLs a served index points at. The
// single-book and library chrome share the index model but use different
// URL namespaces.
type indexLinks struct {
	storyURL func(indexItem) string
	gridURL  func(groupKey string) string
}

func matchHaystack(hay, q string) bool {
	for _, t := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// indexTemplateData builds the shared live-index model. Query state is
// kept in ?s=/?g=/?w=/?q= so links, reloads, and no-JS filtering all
// round-trip through the server; the client script only patches the same
// state without a navigation.
func indexTemplateData(r *http.Request, items []indexItem, excluded []Story, dir string, scriptTag template.HTML, links indexLinks) map[string]any {
	wpx := r.URL.Query().Get("w")
	q := r.URL.Query().Get("q")
	galleryCount := 0
	for _, item := range items {
		if item.Gallery {
			galleryCount++
		}
	}
	hasGallery := galleryCount > 0
	view := r.URL.Query().Get("view")
	if !hasGallery {
		view = "all"
	} else if view != "all" && view != "gallery" {
		// The curated view is the landing view once a book declares one:
		// the exhaustive set stays one click away as "all".
		view = "gallery"
	}
	viewTotal := 0
	for _, item := range items {
		if view != "gallery" || item.Gallery {
			viewTotal++
		}
	}
	baseState := ""
	if wpx != "" {
		baseState += "&w=" + url.QueryEscape(wpx)
	}
	if q != "" {
		baseState += "&q=" + url.QueryEscape(q)
	}
	state := baseState
	if hasGallery {
		state += "&view=" + view
	}
	// Non-matching stories are rendered with a hidden marker rather
	// than omitted: no-JS readers still get the filtered view, and
	// the live filter can un-hide rows when the query changes. The
	// gallery view uses the same mechanism for non-gallery rows.
	entries := make([]entry, len(items))
	matched := 0
	for i, item := range items {
		key := item.Key
		if key == "" {
			key = item.Name
		}
		hay := haystack(item.Story)
		if item.Book != "" {
			hay += " " + strings.ToLower(item.Book)
		}
		it := indexItem{Story: item.Story, Key: key, Book: item.Book}
		hidden := q != "" && !matchHaystack(hay, q)
		if view == "gallery" && !item.Gallery {
			hidden = true
		}
		e := entry{Story: item.Story, Key: key, Book: item.Book, Hay: hay, Blurb: blurb(item.Story), Hidden: hidden}
		e.GroupKey = groupKey(e)
		if item.IsHTTP() {
			// Handler stories replay the app's real response headers,
			// which can include frame-ancestors 'none' / X-Frame-Options:
			// DENY — they may not render inside the iframe, so they
			// open in a new tab with the headers intact.
			e.Href = links.storyURL(it)
			e.Target = "_blank"
		} else {
			e.Href = "?s=" + url.QueryEscape(key) + state
			e.Src = links.storyURL(it)
			if item.Group != "" {
				e.Grid = links.gridURL(groupKey(e))
			}
		}
		if !e.Hidden {
			matched++
		}
		entries[i] = e
	}
	// ?s=<key> selects the previewed story so width switching (a full
	// index reload) keeps it; an unknown or missing key falls back to
	// the first non-HTTP entry.
	sel := r.URL.Query().Get("s")
	known := false
	for _, e := range entries {
		if e.Key == sel && !e.IsHTTP() {
			known = true
			break
		}
	}
	if !known {
		sel = ""
		for _, e := range entries {
			if !e.IsHTTP() && (view != "gallery" || e.Gallery) {
				sel = e.Key
				break
			}
		}
		if sel == "" {
			for _, e := range entries {
				if !e.IsHTTP() {
					sel = e.Key
					break
				}
			}
		}
	}
	groups := groupEntries(entries)
	linkGroups := func(groups []group) {
		for i := range groups {
			if groups[i].Key == "" {
				continue
			}
			groups[i].Href = "?g=" + url.QueryEscape(groups[i].Key) + state
			groups[i].Src = links.gridURL(groups[i].Key)
		}
	}
	linkGroups(groups)
	// ?g=<key> previews the variants grid inside the index frame, the
	// same pane stories render in; the grid page itself stays reachable
	// for a full-width compare.
	g := r.URL.Query().Get("g")
	gName := ""
	src := ""
	if g != "" {
		for _, gr := range groups {
			if gr.Key == g {
				gName = gr.Name
				gridView := ""
				if hasGallery {
					gridView = view
				}
				src = embeddedGridURL(links.gridURL(g), wpx, gridView)
			}
		}
		if src == "" {
			g = ""
		}
	}
	// The toolbar mirrors the selected story: its group, the group's
	// grid, and the story's own URL for opening it in a tab.
	selGroup, selGroupKey, selPos, selGrid, open := "", "", "", "", ""
	for _, e := range entries {
		if e.Key == sel {
			selGroup = e.Group
			if e.Book != "" && e.Group != "" {
				selGroup = e.Book + " / " + e.Group
			}
			selGroupKey, selPos, selGrid, open = groupKey(e), e.Pos, e.Grid, e.Src
			break
		}
	}
	lanes := lanesFromEntries(entries)
	for li := range lanes {
		for ci := range lanes[li].Categories {
			linkGroups(lanes[li].Categories[ci].Groups)
		}
	}
	modeState := baseState
	if g != "" {
		modeState += "&g=" + url.QueryEscape(g)
	} else if sel != "" {
		modeState += "&s=" + url.QueryEscape(sel)
	}
	defaultView := "all"
	if hasGallery {
		defaultView = "gallery"
	}
	td := map[string]any{
		"Dir":          dir,
		"Lanes":        lanes,
		"LaneNav":      len(lanes) > 1,
		"S":            sel,
		"G":            g,
		"GName":        gName,
		"SelGroup":     selGroup,
		"SelGroupKey":  selGroupKey,
		"SelPos":       selPos,
		"W":            wpx,
		"Q":            q,
		"View":         view,
		"DefaultView":  defaultView,
		"HasGallery":   hasGallery,
		"GalleryCount": galleryCount,
		"GalleryHref":  "?view=gallery" + modeState,
		"AllHref":      "?view=all" + modeState,
		"Total":        len(items),
		"ViewTotal":    viewTotal,
		"Matched":      matched,
		"None":         q != "" && matched == 0,
		"Excluded":     excluded,
		"Widths":       []string{"", "320", "360", "768"},
		"ScriptTag":    scriptTag,
	}
	if g != "" {
		td["Src"] = src
		td["OpenHref"] = links.gridURL(g)
	} else {
		td["Src"] = open
		td["OpenHref"] = open
		td["Sized"] = wpx != "" && sel != ""
		if selGrid != "" {
			td["GridHref"] = "?g=" + url.QueryEscape(selGroupKey) + state
			td["GridSrc"] = selGrid
		}
	}
	return td
}
