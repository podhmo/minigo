package vm

import (
	"os"
	"strings"
	"unicode"

	"github.com/podhmo/minigo/internal/runtime"
)

// sourceSnippet renders one source line in the traceback's trimmed form and,
// when column is exact, the 1-based display cell of its caret. token columns
// count bytes; the caret counts approximate terminal display cells after tabs
// are expanded. Leading whitespace is removed by the
// traceback format, so the byte position is adjusted before it is mapped to
// display cells.
func sourceSnippet(line string, column int, exact bool) (text string, caret int) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", 0
	}
	text = expandTabs(trimmed)
	if !exact || column < 1 {
		return text, 0
	}
	leading := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
	rel := column - 1 - leading
	if rel < 0 {
		rel = 0
	}
	if rel > len(trimmed) {
		rel = len(trimmed)
	}
	return text, displayOffset(trimmed, rel) + 1
}

// displayOffset counts display cells in text before byte offset off. A tab
// is four cells because expandTabs renders it as four spaces; combining marks
// are zero and East Asian wide runes are two, approximating terminal width.
func displayOffset(text string, off int) int {
	cells := 0
	for i, r := range text {
		if i >= off {
			break
		}
		if r == '\t' {
			cells += 4
		} else {
			cells += runeDisplayCells(r)
		}
	}
	return cells
}

// runeDisplayCells approximates terminal width without taking a dependency
// on a wcwidth table. The wide ranges follow the common East Asian Width=W/F
// blocks; ambiguous-width runes stay one cell, matching most modern terminal
// defaults outside an East Asian locale.
func runeDisplayCells(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) ||
		r == 0x200b || (r >= 0xfe00 && r <= 0xfe0f) {
		return 0
	}
	for _, rg := range [][2]rune{
		{0x1100, 0x115f},   // Hangul Jamo
		{0x2e80, 0xa4cf},   // CJK radicals through Yi
		{0xac00, 0xd7a3},   // Hangul syllables
		{0xf900, 0xfaff},   // CJK compatibility ideographs
		{0xfe30, 0xfe4f},   // CJK compatibility forms
		{0xff00, 0xff60},   // fullwidth forms
		{0xffe0, 0xffe6},   // fullwidth signs
		{0x1f300, 0x1faff}, // emoji and symbols
		{0x20000, 0x2fffd}, // supplementary ideographs
		{0x30000, 0x3fffd}, // extension G and later planes
	} {
		if r >= rg[0] && r <= rg[1] {
			return 2
		}
	}
	return 1
}

// expandTabs renders tabs in a source snippet as four spaces so the caret's
// display-cell accounting matches the visible text.
func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	return strings.ReplaceAll(s, "\t", "    ")
}

// sourceLine returns the raw text of filename:line for traceback snippets.
// In-memory sources (REPL, generated files) come from syntax.File.Src;
// others are read from disk, but only when filename is a file the package
// actually loaded — never an arbitrary path — so an error message cannot
// leak text outside what the script already ran. Failures are silent — a
// traceback must never itself fail.
func (v *VM) sourceLine(pkg *runtime.Package, filename string, line int) string {
	if pkg == nil || pkg.FileByName == nil {
		return ""
	}
	sf := pkg.FileByName[filename]
	if sf == nil {
		return ""
	}
	if sf.Src != nil {
		return nthLine(sf.Src, line)
	}
	if v.srcCache == nil {
		v.srcCache = map[string][]string{}
	}
	lines, ok := v.srcCache[filename]
	if !ok {
		data, err := os.ReadFile(filename)
		if err != nil {
			v.srcCache[filename] = nil
			return ""
		}
		lines = strings.Split(string(data), "\n")
		v.srcCache[filename] = lines
	}
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// nthLine returns src's line-th line without its newline; "" when out of
// range.
func nthLine(src []byte, line int) string {
	if line < 1 {
		return ""
	}
	for i, l := range strings.Split(string(src), "\n") {
		if i == line-1 {
			return l
		}
	}
	return ""
}
