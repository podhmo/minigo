// Package storybook discovers and renders "stories" — functions a
// net/http application keeps in build-tagged files — without building
// the application.
//
// A story is an exported func in a file the default build excludes but
// a tagged build (the book's [Book.Tag], conventionally "story")
// selects, in one of two shapes:
//
//	func StoryXxx()                                  // [KindPrint]: writes HTML to stdout
//	func StoryHttpXxx(w http.ResponseWriter, r *http.Request) // [KindHTTP]: handler-shaped
//
// [Discover] scans a package directory for those functions; [Book]
// adds the render loop a preview server needs: it keeps one configured
// base [*minigo.Engine] and forks a session ([minigo.Engine.NewSession]) per
// render, so a source, template, or //go:embed edit shows up on the
// next call while bound packages stay loaded — every render reads the
// current file contents; no restart is needed to pick up edits. Print
// stories render by capturing stdout; handler stories drive an
// [httptest.ResponseRecorder] so status code and headers are captured
// too.
//
// A story's doc comment can declare browsing metadata without changing
// rendering, checking, or the story kind:
//
//	//storybook:rendergroup <renderFunc>
//	//storybook:category <name>
//	//storybook:gallery
//
// `rendergroup` names the render function whose variants grid the print
// story belongs to, overriding the last-call heuristic. It is valid only
// on print stories; handler stories stay ungrouped because the grid frames
// printable pages. `category` is the exact sidebar navigation label after
// trimming the marker text, may contain spaces, and is orthogonal to the
// rendergroup. `gallery` takes no argument and marks the story as part of
// the curated representative subset; unmarked stories remain in the full
// test set. When a book has any gallery story, its index defaults to the
// gallery view with an all-story view beside it, while [Book.Check] still
// covers every story. Category and gallery are valid on both story kinds.
//
// Each known marker may appear at most once. A missing argument, an
// argument on gallery, a duplicate, or a rendergroup on a handler story is
// a discovery error. Unknown marker names are ignored so newer story files
// remain readable by older books.
//
// [Book.Watch] is the opt-in browser side of that loop: while it runs,
// file changes under the book's directory publish a reload to every
// open page embedding [Book.ScriptTag].
//
// The package also carries the browsing chrome a preview server needs:
// [Book.Handler] serves the index (sidebar, filter, width presets),
// /story/<Name>, /grid/<group> and the book's /static/ assets, with
// [Book.Fallback] as the catch-all for an application's own routes;
// [Book.Export] writes the same pages as a static snapshot. [Library]
// composes several independent books into one live index and delegates
// each render back to the book that owns it.
package storybook
