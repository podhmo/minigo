package runtime

import (
	"go/ast"
	"strings"
)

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

// reflectBoundTdSpelling spells a concrete typedef bound to a type
// parameter the way reflect encodes it inside an instantiation name.
// It is the typedef-level counterpart of [TypReflectSpelling] for
// positions source syntax cannot reach; shapes without an exact
// channel yield a never-matching placeholder.
func reflectBoundTdSpelling(td *TypeDef) string {
	if td == nil {
		return "\x00bound"
	}
	if td.Name == "" {
		if td.Anon != nil {
			return TypReflectSpelling(td.Anon, td)
		}
		return "\x00bound"
	}
	if td.Pkg == nil {
		if td.Name == "any" {
			return "interface {}"
		}
		return canonBasicName(td.Name)
	}
	name := td.Name
	path := td.Pkg.Path
	if path != "" {
		name = strings.TrimPrefix(name, path+".")
	}
	if td.Pkg.Name != "" {
		name = strings.TrimPrefix(name, td.Pkg.Name+".")
	}
	if path == "" || name == "" {
		return "\x00bound"
	}
	base := path + "." + name
	if len(td.TParams) == 0 {
		return base
	}
	_, own := InstArgs(td)
	if len(own) == 0 {
		return "\x00bound"
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		atd, ok := a.Value.(*TypeDef)
		if !a.Bound || !ok {
			return "\x00bound"
		}
		args = append(args, reflectBoundTdSpelling(atd))
	}
	return base + "[" + strings.Join(args, ",") + "]"
}
