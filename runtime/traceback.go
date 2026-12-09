package runtime

import (
	"fmt"
	"os"
	"strings"
)

// TracebackMode selects how a collected traceback renders. The empty mode
// inherits MINIGO_TRACEBACK at render time for errors built outside a VM;
// VM-collected errors stamp an explicit mode when their execution starts.
type TracebackMode string

const (
	// TracebackFolded folds noisy interpreted standard-library frames.
	TracebackFolded TracebackMode = "folded"
	// TracebackFull renders every collected frame.
	TracebackFull TracebackMode = "all"
)

// TracebackFrame is optional metadata for one entry in Trap.Frames or
// Panic.Frames. FrameInfo is positionally aligned with Frames when the VM
// collected the trace; manually built errors may leave it empty.
type TracebackFrame struct {
	PackagePath string
	Standard    bool // interpreted standard-library source frame
}

// AddTracebackFrame appends one rendered frame and its metadata, padding
// metadata for any pre-existing manually appended frame so the two slices
// stay aligned once this API is used.
func (t *Trap) AddTracebackFrame(frame string, info TracebackFrame) {
	addTracebackFrame(&t.Frames, &t.FrameInfo, frame, info)
}

// AddTracebackFrame appends one rendered frame and its metadata.
func (p *Panic) AddTracebackFrame(frame string, info TracebackFrame) {
	addTracebackFrame(&p.Frames, &p.FrameInfo, frame, info)
}

func addTracebackFrame(frames *[]string, infos *[]TracebackFrame, frame string, info TracebackFrame) {
	for len(*infos) < len(*frames) {
		*infos = append(*infos, TracebackFrame{})
	}
	*frames = append(*frames, frame)
	*infos = append(*infos, info)
}

type tracebackEntry struct {
	text string
	info TracebackFrame
}

// maxTracebackEntries bounds how many frames Error() renders; the full
// list stays in Frames for programmatic use, but a runaway recursion
// shouldn't dump tens of thousands of lines. Long traces keep both ends —
// the innermost frames where the failure happened and the outermost entry
// points — with the middle elided.
const maxTracebackEntries = 1000

func renderFrames(frames []string, infos []TracebackFrame, mode TracebackMode) string {
	if mode == "" {
		mode = TracebackFolded
		if os.Getenv("MINIGO_TRACEBACK") == "all" {
			mode = TracebackFull
		}
	}
	entries := traceEntries(frames, infos)
	if mode != TracebackFull {
		entries = foldStdlibFrames(entries)
	}
	entries = foldRepeatedFrames(entries)
	texts := make([]string, len(entries))
	for i, e := range entries {
		texts[i] = e.text
	}
	if len(texts) <= maxTracebackEntries {
		return strings.Join(texts, "\n")
	}
	half := maxTracebackEntries / 2
	return strings.Join(texts[:half], "\n") +
		fmt.Sprintf("\n... %d frames elided ...\n", len(texts)-maxTracebackEntries) +
		strings.Join(texts[len(texts)-half:], "\n")
}

func traceEntries(frames []string, infos []TracebackFrame) []tracebackEntry {
	entries := make([]tracebackEntry, len(frames))
	for i, frame := range frames {
		entries[i].text = frame
		if i < len(infos) {
			entries[i].info = infos[i]
		}
	}
	return entries
}

// maxRunShown bounds how many entries of one repeated run render
// verbatim before folding: a stack trace with ~50 real frames is still
// debuggable, while a runaway recursion's thousands are not.
const maxRunShown = 50

// foldRepeatedFrames collapses long runs of the same entry into
// "<entry> x50\n... repeated N more times ..." — a bounded-verbosity
// version of the fold CPython does for a RecursionError. A
// stack-exhausted recursion otherwise renders the same frame hundreds of
// times, which is noise for a human and context poison for an agent;
// keeping the run's first maxRunShown preserves the depth feel. Folding
// runs before the head/tail cap so the cap measures the folded list.
func foldRepeatedFrames(entries []tracebackEntry) []tracebackEntry {
	out := make([]tracebackEntry, 0, len(entries))
	for i := 0; i < len(entries); {
		j := i + 1
		for j < len(entries) && entries[j].text == entries[i].text {
			j++
		}
		if n := j - i; n > maxRunShown {
			out = append(out, entries[i:i+maxRunShown]...)
			out = append(out, tracebackEntry{text: fmt.Sprintf("... repeated %d more times ...", n-maxRunShown)})
		} else {
			out = append(out, entries[i:j]...)
		}
		i = j
	}
	return out
}

// foldStdlibFrames hides interpreted standard-library internals behind
// one marker per contiguous package run. The user frame that entered the
// stdlib remains visible around the marker; MINIGO_TRACEBACK=all disables
// this fold for debugging the interpreter itself.
func foldStdlibFrames(entries []tracebackEntry) []tracebackEntry {
	out := make([]tracebackEntry, 0, len(entries))
	for i := 0; i < len(entries); {
		if !entries[i].info.Standard {
			out = append(out, entries[i])
			i++
			continue
		}
		pkg := entries[i].info.PackagePath
		j := i + 1
		for j < len(entries) && entries[j].info.Standard && entries[j].info.PackagePath == pkg {
			j++
		}
		if pkg == "" {
			pkg = "stdlib"
		}
		n := j - i
		noun := "frames"
		if n == 1 {
			noun = "frame"
		}
		out = append(out, tracebackEntry{text: fmt.Sprintf("... %d %s in %s ...", n, noun, pkg)})
		i = j
	}
	return out
}
