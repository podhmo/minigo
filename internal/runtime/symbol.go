package runtime

import (
	"fmt"
	"strings"
)

// PublicPath is the import path of p as go reports it: the external package
// of a test is loaded as "p_test [p.test]".
func PublicPath(p *Package) string {
	path, _, _ := strings.Cut(p.Path, " [")
	return path
}

// SymbolPath is how go's symbol table spells the package of a function:
// "main" for a program, else the import path with the characters escaped
// that a symbol name cannot hold (gopkg.in/yaml%2ev3).
func SymbolPath(p *Package) string {
	path := PublicPath(p)
	switch {
	case p.Name == "main":
		return "main"
	case path == "" || strings.HasPrefix(path, "<"):
		return p.Name // loaded from a directory outside a module
	}
	var sb strings.Builder
	slash := strings.LastIndexByte(path, '/')
	for i := range len(path) {
		c := path[i]
		if c <= ' ' || c == '%' || c == '"' || c >= 0x7f || c == '.' && i > slash {
			fmt.Fprintf(&sb, "%%%02x", c)
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}
