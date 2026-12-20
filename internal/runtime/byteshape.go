package runtime

import "go/ast"

// ByteTyp reports whether td is exactly the predeclared byte/uint8
// element type — a user-defined byte-kind type must keep its element tag.
func ByteTyp(td *TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Name != "" {
		// A declaration can shadow the predeclared name (`type byte
		// string`). Only the universe-scope typedef has no declaration
		// site or package identity.
		if td.Spec != nil || td.Pkg != nil || td.File != nil || td.Local {
			return false
		}
		return TypIdenticalStrict(td, BasicTypedef("byte"))
	}
	if id, ok := TypeExpr(td).(*ast.Ident); ok {
		return id.Name == "byte" || id.Name == "uint8"
	}
	return false
}

// ByteSliceTyp reports whether td is a byte/uint8 slice shape.
func ByteSliceTyp(td *TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Elem != nil {
		return ByteTyp(td.Elem)
	}
	at, ok := TypeExpr(td).(*ast.ArrayType)
	if !ok {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	return ok && (id.Name == "byte" || id.Name == "uint8")
}
