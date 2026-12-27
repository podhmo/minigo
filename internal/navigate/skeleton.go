package navigate

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"unicode/utf8"

	"github.com/podhmo/minigo/syntax"
)

// skeleton.go saves most of the time a search takes: parsing. What a
// package declares does not depend on function bodies, so they are blanked
// before parsing, and refs parses only those that spell the name it looks
// for. Blanks keep every position as it is in the source.

// bodies finds the function declarations of src and returns what is between
// their braces, as offsets. ok is false when the braces do not add up: src
// has to be parsed as it is. A declaration that does not start a line is
// left out.
func bodies(src []byte) (out [][2]int, ok bool) {
	depth := 0
	for i := 0; i < len(src); {
		if depth == 0 && (i == 0 || src[i-1] == '\n') && bytes.HasPrefix(src[i:], []byte("func ")) {
			from, to, ok := functionBody(src, i+len("func"))
			if !ok {
				return nil, false
			}
			if from < to {
				out = append(out, [2]int{from, to})
			}
			i = to + 1 // past the brace or the line end
			continue
		}
		switch src[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
		i = skipToken(src, i)
	}
	return out, depth == 0
}

// areBodies reports whether the ranges that bodies found are bodies to the
// parser too, and not, say, the fields of a result type.
func areBodies(f *ast.File, ranges [][2]int) bool {
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil || len(ranges) == 0 {
			continue
		}
		from, to := int(fd.Body.Lbrace-f.FileStart)+1, int(fd.Body.Rbrace-f.FileStart)
		if ranges[0] == [2]int{from, to} {
			ranges = ranges[1:]
		}
	}
	return len(ranges) == 0
}

// blank returns src with spaces in the ranges, except for line ends.
func blank(src []byte, ranges [][2]int) []byte {
	out := bytes.Clone(src)
	for _, r := range ranges {
		part := out[r[0]:r[1]]
		for i, c := range part {
			if c != '\n' {
				part[i] = ' '
			}
		}
	}
	return out
}

// functionBody finds what is between the braces of the function whose
// signature continues at i. A function without a body gives an empty range.
func functionBody(src []byte, i int) (from, to int, ok bool) {
	depth := 0
	for i < len(src) {
		switch src[i] {
		case '\n':
			if depth == 0 {
				return i, i, true
			}
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case '{':
			end, ok := closingBrace(src, i+1)
			if !ok {
				return 0, 0, false
			}
			before := bytes.TrimRight(src[:i], " \t")
			if depth == 0 && !bytes.HasSuffix(before, []byte("interface")) && !bytes.HasSuffix(before, []byte("struct")) {
				return i + 1, end, true
			}
			i = end
		}
		i = skipToken(src, i)
	}
	return i, i, depth == 0
}

// closingBrace returns the index of the brace that closes the block whose
// content starts at i. A declaration at the start of a line inside the
// block means that a brace is missing before it.
func closingBrace(src []byte, i int) (end int, ok bool) {
	for depth := 1; i < len(src); {
		switch src[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i, true
			}
		case '\n':
			for _, keyword := range []string{"func ", "type ", "var ", "const "} {
				if bytes.HasPrefix(src[i+1:], []byte(keyword)) {
					return 0, false
				}
			}
		}
		i = skipToken(src, i)
	}
	return 0, false
}

// skipToken returns the index after the comment, string or character
// literal at i, or i+1.
func skipToken(src []byte, i int) int {
	until := func(from int, end string) int {
		if j := bytes.Index(src[from:], []byte(end)); j >= 0 {
			return from + j + len(end)
		}
		return len(src)
	}
	switch c := src[i]; c {
	case '`':
		return until(i+1, "`")
	case '"', '\'':
		for i++; i < len(src) && src[i] != c && src[i] != '\n'; i++ {
			if src[i] == '\\' {
				i++
			}
		}
	case '/':
		if i+1 < len(src) && src[i+1] == '*' {
			return until(i+2, "*/")
		}
		if i+1 < len(src) && src[i+1] == '/' {
			return until(i, "\n") - 1 // the line end counts
		}
	}
	return min(i+1, len(src))
}

// withBodies replaces the ast and scopes of a file while its function
// bodies are searched. err is a syntax error in one of them.
type withBodies struct {
	ast    *ast.File
	scopes map[ast.Decl]*syntax.LocalScopes
	err    error
}

// parseBodies parses f again, with the function bodies that spell name.
// The positions are those of f.ast. It does not change f, so that files
// can be parsed concurrently.
func (f *file) parseBodies(name string) withBodies {
	out := withBodies{ast: f.ast, scopes: map[ast.Decl]*syntax.LocalScopes{}}
	var unwanted [][2]int
	for _, b := range f.blanked {
		if nextWord(f.src[b[0]:b[1]], name, 0) < 0 {
			unwanted = append(unwanted, b)
		}
	}
	if len(unwanted) < len(f.blanked) {
		fset := token.NewFileSet()
		if pad := int(f.ast.FileStart) - fset.Base() - 1; pad >= 0 {
			fset.AddFile("", fset.Base(), pad)
		}
		out.ast, out.err = parser.ParseFile(fset, f.name, blank(f.src, unwanted), parser.SkipObjectResolution)
	}
	// Nearly every use asks for the scopes around it.
	for _, decl := range out.ast.Decls {
		from, to := int(decl.Pos()-f.ast.FileStart), int(decl.End()-f.ast.FileStart)
		if _, isFunc := decl.(*ast.FuncDecl); isFunc && nextWord(f.src[from:min(to, len(f.src))], name, 0) >= 0 {
			out.scopes[decl] = declScopes(decl)
		}
	}
	return out
}

// nextWord returns the index of the first place at or after from where src
// spells name and not just a part of a longer word, or -1.
func nextWord(src []byte, name string, from int) int {
	inWord := func(i int) bool {
		if i < 0 || i >= len(src) {
			return false
		}
		c := src[i]
		return c == '_' || c >= utf8.RuneSelf || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
	}
	for {
		i := bytes.Index(src[from:], []byte(name))
		if i < 0 {
			return -1
		}
		i += from
		from = i + len(name)
		if !inWord(i-1) && !inWord(from) {
			return i
		}
	}
}
