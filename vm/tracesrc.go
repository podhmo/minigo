package vm

import (
	"os"
	"strings"
	"unicode"

	"github.com/podhmo/minigo/runtime"
)

// sourceSnippet renders one source line in the traceback's trimmed form and,
// when column is exact, the 1-based display cell of its caret. token columns
// count bytes; the caret counts display cells after tabs are expanded, like
// the surrounding terminal output. Leading whitespace is removed by the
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

// displayOffset counts display cells in text before byte offset off. Every
// rune is one cell except a tab, which expandTabs renders as four spaces.
func displayOffset(text string, off int) int {
	cells := 0
	for i, r := range text {
		if i >= off {
			break
		}
		if r == '\t' {
			cells += 4
		} else {
			cells++
		}
	}
	return cells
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
