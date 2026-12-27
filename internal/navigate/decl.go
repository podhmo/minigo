package navigate

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/syntax"
)

// Decl is one declaration. Which of the optional fields are set depends
// on the query that returned it.
type Decl struct {
	Symbol    string `json:"symbol"` // import/path.Name or import/path.Type.Member
	Kind      string `json:"kind"`   // func, method, type, const, var or field
	Signature string `json:"signature"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"end_line"`
	Test      bool   `json:"test,omitempty"` // declared in a _test.go file

	Doc    string `json:"doc,omitempty"`
	Source string `json:"source,omitempty"`
	// SourceLine is the line Source starts on; EndLine is then its last.
	SourceLine int     `json:"source_line,omitempty"`
	Binding    string  `json:"binding,omitempty"` // see [Navigator.Doc]
	Members    []*Decl `json:"members,omitempty"`

	pkg   *pkg
	file  *file
	owner string // the type of a method or field
	name  string
	node  ast.Node // *ast.FuncDecl, *ast.TypeSpec, *ast.ValueSpec or *ast.Field
	group *ast.GenDecl
	index int // position among the names of a ValueSpec or Field
}

// local is the symbol without its import path.
func (d *Decl) local() string {
	if d.owner != "" {
		return d.owner + "." + d.name
	}
	return d.name
}

func (d *Decl) exported() bool {
	return ast.IsExported(d.name) && (d.owner == "" || ast.IsExported(d.owner))
}

// all returns the package's top-level declarations and methods, in file
// and source order. Blank names are left out.
func (n *Navigator) all(p *pkg) []*Decl {
	if p.decls != nil {
		return p.decls
	}
	for _, f := range p.files {
		p.decls = append(p.decls, n.fileDecls(p, f)...)
	}
	return p.decls
}

func (n *Navigator) fileDecls(p *pkg, f *file) []*Decl {
	var out []*Decl
	add := func(d *Decl, id *ast.Ident) {
		if id.Name != "_" {
			out = append(out, n.fill(d, p, f, id))
		}
	}
	for _, decl := range f.ast.Decls {
		switch x := decl.(type) {
		case *ast.FuncDecl:
			d := &Decl{Kind: "func", node: x}
			if x.Recv != nil && len(x.Recv.List) > 0 {
				d.Kind, d.owner = "method", syntax.AnonFieldName(x.Recv.List[0].Type)
			}
			add(d, x.Name)
		case *ast.GenDecl:
			for _, spec := range x.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					add(&Decl{Kind: "type", node: s, group: x}, s.Name)
				case *ast.ValueSpec:
					for i, id := range s.Names {
						add(&Decl{Kind: x.Tok.String(), node: s, group: x, index: i}, id)
					}
				}
			}
		}
	}
	return out
}

// members returns the fields of a struct type or the methods and embedded
// types an interface type writes out. Declared methods are in all.
func (n *Navigator) members(t *Decl) []*Decl {
	spec, ok := t.node.(*ast.TypeSpec)
	if !ok {
		return nil
	}
	var fl *ast.FieldList
	switch x := spec.Type.(type) {
	case *ast.StructType:
		fl = x.Fields
	case *ast.InterfaceType:
		fl = x.Methods
	}
	if fl == nil {
		return nil
	}
	var out []*Decl
	for _, f := range fl.List {
		if len(f.Names) == 0 { // embedded; a constraint term has no name
			if name := syntax.AnonFieldName(f.Type); name != "" {
				out = append(out, n.fill(&Decl{Kind: "field", owner: t.name, node: f}, t.pkg, t.file, &ast.Ident{NamePos: embeddedPos(f.Type), Name: name}))
			}
			continue
		}
		kind := "field"
		if _, ok := spec.Type.(*ast.InterfaceType); ok {
			kind = "method"
		}
		for i, id := range f.Names {
			if id.Name != "_" {
				out = append(out, n.fill(&Decl{Kind: kind, owner: t.name, node: f, index: i}, t.pkg, t.file, id))
			}
		}
	}
	return out
}

// embeddedPos is where an embedded field's name is written: T in *pkg.T[A].
func embeddedPos(x ast.Expr) token.Pos {
	switch t := x.(type) {
	case *ast.StarExpr:
		return embeddedPos(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Pos()
	case *ast.IndexExpr:
		return embeddedPos(t.X)
	case *ast.IndexListExpr:
		return embeddedPos(t.X)
	}
	return x.Pos()
}

func (n *Navigator) fill(d *Decl, p *pkg, f *file, id *ast.Ident) *Decl {
	d.pkg, d.file, d.name = p, f, id.Name
	d.Symbol = p.path + "." + d.local()
	// PositionFor ignores //line directives: the answer is where to open
	// the file, not where generated code claims to come from.
	pos := n.fset.PositionFor(id.Pos(), false)
	d.File, d.Line, d.Column = n.rel(f.name), pos.Line, pos.Column
	d.EndLine = n.fset.PositionFor(d.node.End(), false).Line
	d.Test = f.test
	return d
}

// sign fills in the signatures, which are too slow to print for every
// declaration a search walks over, and returns ds.
func sign(ds []*Decl) []*Decl {
	for _, d := range ds {
		if d.Signature == "" {
			d.Signature = signature(d)
		}
		sign(d.Members)
	}
	return ds
}

// signature spells the declaration on one line, without a func's body, a
// struct's fields or an interface's methods.
func signature(d *Decl) string {
	switch x := d.node.(type) {
	case *ast.FuncDecl:
		return oneLine(&ast.FuncDecl{Recv: x.Recv, Name: x.Name, Type: x.Type})
	case *ast.TypeSpec:
		s := *x
		s.Doc, s.Comment = nil, nil
		switch x.Type.(type) {
		case *ast.StructType:
			s.Type = ast.NewIdent("struct")
		case *ast.InterfaceType:
			s.Type = ast.NewIdent("interface")
		}
		return oneLine(&ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{&s}})
	case *ast.ValueSpec:
		s := &ast.ValueSpec{Names: x.Names[d.index : d.index+1], Type: x.Type}
		if len(x.Values) == len(x.Names) {
			if v, ok := x.Values[d.index].(*ast.BasicLit); ok && len(v.Value) <= 60 {
				s.Values = []ast.Expr{v}
			}
		}
		return oneLine(&ast.GenDecl{Tok: d.group.Tok, Specs: []ast.Spec{s}})
	case *ast.Field:
		if len(x.Names) == 0 {
			return oneLine(x.Type)
		}
		if ft, ok := x.Type.(*ast.FuncType); ok && d.Kind == "method" {
			return d.name + strings.TrimPrefix(oneLine(ft), "func")
		}
		return d.name + " " + oneLine(x.Type)
	}
	return ""
}

// oneLine prints a node on a single line. A node printed with a FileSet
// that does not know its positions has no line breaks to preserve, so only
// those the syntax needs (a struct type inside a signature) remain.
func oneLine(node any) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), node); err != nil {
		return ""
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

// comments returns the doc comment group of d: its own, or its group's
// when the group declares nothing else.
func (d *Decl) comments() *ast.CommentGroup {
	var own *ast.CommentGroup
	switch x := d.node.(type) {
	case *ast.FuncDecl:
		return x.Doc
	case *ast.TypeSpec:
		own = x.Doc
	case *ast.ValueSpec:
		if own = x.Doc; own == nil {
			own = x.Comment
		}
	case *ast.Field:
		if own = x.Doc; own == nil {
			own = x.Comment
		}
		return own
	}
	if own == nil && d.group != nil && len(d.group.Specs) == 1 {
		return d.group.Doc
	}
	return own
}

func (d *Decl) doc() string {
	return strings.TrimSpace(d.comments().Text())
}

// span is the source range that shows d on its own: its doc comment and
// declaration. A const that depends on its group (iota, or an omitted
// value) needs the whole group.
func (d *Decl) span() (from, to token.Pos) {
	node := d.node
	if g := d.group; g != nil {
		if !g.Lparen.IsValid() || (g.Tok == token.CONST && dependsOnGroup(d.node.(*ast.ValueSpec))) {
			from, to = g.Pos(), g.End()
			if g.Doc != nil {
				from = g.Doc.Pos()
			}
			return from, to
		}
	}
	from, to = node.Pos(), node.End()
	if c := d.comments(); c != nil {
		from, to = min(from, c.Pos()), max(to, c.End())
	}
	return from, to
}

func dependsOnGroup(s *ast.ValueSpec) bool {
	if len(s.Values) == 0 {
		return true
	}
	found := false
	for _, v := range s.Values {
		ast.Inspect(v, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "iota" {
				found = true
			}
			return !found
		})
	}
	return found
}

// source returns the lines of span verbatim, with the first and last line
// number.
func (n *Navigator) source(d *Decl) (text string, first, last int) {
	from, to := d.span()
	tf := n.fset.File(from)
	first = tf.PositionFor(from, false).Line
	last = tf.PositionFor(to, false).Line
	start := tf.Offset(tf.LineStart(first))
	end := len(d.file.src)
	if last < tf.LineCount() {
		end = tf.Offset(tf.LineStart(last + 1))
	}
	return strings.TrimRight(string(d.file.src[start:end]), "\r\n"), first, last
}
