package runtime

import "go/ast"

// TypReflectSpelling renders e the way reflect encodes a type inside an
// instantiated generic's Name: composite forms follow Type.String, but
// named types qualify by full import path rather than package clause
// name. Shapes source syntax cannot settle exactly — embedded interface
// elements, which reflect expands into the flattened method set, or
// type-parameter references — yield a placeholder that never matches a
// real encoding, so a caller comparing names rejects conservatively.
func TypReflectSpelling(e ast.Expr, ctx *TypeDef) string {
	rc := &TypeDef{reflectMode: true}
	if ctx != nil {
		// a shallow spelling-context clone: TypeDef carries atomics a
		// struct copy must not duplicate, and only these fields feed
		// the spelling walk.
		rc = &TypeDef{
			Pkg: ctx.Pkg, File: ctx.File, Binds: ctx.Binds,
			LocalTypes: ctx.LocalTypes, OuterSpell: ctx.OuterSpell,
			inInstArgs: ctx.inInstArgs, reflectMode: true,
		}
	}
	return TypGoSpelling(e, rc)
}
