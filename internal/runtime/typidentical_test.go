package runtime

import (
	"go/ast"
	"testing"
)

func TestTypIdenticalPointerForms(t *testing.T) {
	spelled := func(name string) *TypeDef {
		return &TypeDef{Kind: KindPointer, Anon: &ast.StarExpr{X: ast.NewIdent(name)}}
	}
	fromValue := func(name string) *TypeDef {
		return &TypeDef{Kind: KindPointer, Elem: BasicTypedef(name)}
	}
	tests := []struct {
		name string
		a, b *TypeDef
		want bool
	}{
		{"same", spelled("int"), fromValue("int"), true},
		{"same, swapped", fromValue("int"), spelled("int"), true},
		{"different", spelled("int"), fromValue("string"), false},
		{"unknown element", spelled("int"), &TypeDef{Kind: KindPointer}, false},
	}
	for _, tt := range tests {
		if got := TypIdentical(tt.a, tt.b); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
