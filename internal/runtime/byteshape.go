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

// CloneBytes copies a byte backing while preserving the nil/empty
// distinction and capping the clone at its length.
func CloneBytes(x []byte) []byte {
	if x == nil {
		return nil
	}
	// append([]byte{}, x...) deliberately avoids x[:0:0]: cloning a
	// zero-length subslice through that form keeps the original backing
	// array live through the shared data pointer (go.dev/issue/68488).
	return append([]byte{}, x...)
}

// CloneBytesFull copies a byte backing including spare capacity, so the
// clone's len and cap both match the source header.
func CloneBytesFull(x []byte) []byte {
	if x == nil {
		return nil
	}
	full := make([]byte, cap(x))
	copy(full, x[:cap(x)])
	return full[:len(x)]
}
