package stdfmt

import (
	"fmt"
	"go/ast"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/minireflect"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// hiding says whether fmt may call the methods of a value. It may not when
// the value was reached through an unexported field.
type hiding int

const (
	visible hiding = iota
	// hiddenEmbedded is an embedded field of an unexported type, whose own
	// exported fields are visible again.
	hiddenEmbedded
	hidden
)

// child returns the state to render x, a part of what s renders, with.
func (s *fmtValue) child(x runtime.Value, et *runtime.TypeDef) *fmtValue {
	hide := s.hide
	if hide != visible {
		hide = hidden
	}
	return &fmtValue{c: s.c, nilSyntax: s.nilSyntax, x: x, et: et, depth: s.depth + 1, hide: hide}
}

// field returns the state to render field i of st with.
func (s *fmtValue) field(st *runtime.Struct, i int) *fmtValue {
	fv := s.child(st.Fields[i], stdlib.FieldTypOf(st.Def, i))
	if s.hide == hiddenEmbedded {
		fv.hide = visible
	}
	if fv.hide == visible && i < len(st.Def.Fields) && !ast.IsExported(st.Def.Fields[i]) {
		fv.hide = hidden
		if slices.Contains(st.Def.EmbedIdx, i) {
			fv.hide = hiddenEmbedded
		}
	}
	return fv
}

// hiddenField holds a host value where the host's fmt does not call its
// methods either.
type hiddenField struct{ v any }

// hiddenHost renders x, a hidden value of a type that is compiled in. ok is
// false for any other value.
func hiddenHost(x runtime.Value, verb rune, f fmt.State) (out string, ok bool) {
	v, ok := hostValueOf(x)
	if !ok {
		return "", false
	}
	out = fmt.Sprintf(formatOf(f, verb), hiddenField{v})
	open := "{"
	switch {
	case verb == 'v' && f.Flag('#'):
		open = "stdfmt.hiddenField{v:"
	case verb == 'v' && f.Flag('+'):
		open = "{v:"
	}
	return strings.TrimSuffix(strings.TrimPrefix(out, open), "}"), true
}

// hostValueOf returns the Go value that x stands for when its type is one
// that is compiled in.
func hostValueOf(x runtime.Value) (any, bool) {
	switch v := x.(type) {
	case *runtime.Named:
		if v.Typ == nil || v.Typ.File != nil {
			return nil, false
		}
		if v.Typ.HostScalar != nil {
			return runtime.HostScalarOf(v.Typ, v.V)
		}
		if v.Typ.Kind == runtime.KindInterface || v.Typ.IfaceBase {
			return hostValueOf(v.V)
		}
		return hostbridge.HostStructValue(v)
	case *runtime.GoValue:
		switch hv := v.V.(type) {
		case *minireflect.RValue, *minireflect.RType:
			return nil, false
		case interface{ APIType() reflect.Type }:
			u, ok := v.V.(interface{ UnwrapHost() any })
			if !ok {
				return nil, false
			}
			f, ok := u.UnwrapHost().(*os.File)
			return f, ok
		default:
			return hv, hv != nil
		}
	}
	return nil, false
}

// addrString spells the address of x the way %p does.
func addrString(x runtime.Value) string {
	if a, ok := runtime.AddrOf(x); ok {
		return fmt.Sprintf("%#x", a)
	}
	return fmt.Sprintf("%p", x)
}
