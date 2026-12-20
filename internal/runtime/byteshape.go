package runtime

import "go/ast"

// ByteTyp reports whether td is exactly the predeclared byte/uint8
// element type — a user-defined byte-kind type must keep its element tag.
func ByteTyp(td *TypeDef) bool {
	if td == nil {
		return false
	}
	if td.Name == "byte" || td.Name == "uint8" {
		return true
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
