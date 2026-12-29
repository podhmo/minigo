package hostbridge

import (
	"html/template"
	"reflect"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	texttemplate "text/template"
	"text/template/parse"
	"weak"

	"github.com/podhmo/minigo/internal/runtime"
)

// memberNames is the set of field and method names that a running template
// spells. A script value crosses to a template as a struct whose fields
// hold the results of its methods (see [structDataHost]); a method that no
// template names must not run at all, since it may do anything — render the
// template again, or start the program. A nil set is a host call that is no
// template's, whose needs are unknown.
type memberNames struct {
	set map[string]bool
	key string // the names, sorted and joined: equal sets have equal keys
	// slots are the slots of the script types met so far (see [scriptScalar]).
	slots map[*runtime.TypeDef]int
}

func (n *memberNames) wants(name string) bool { return n == nil || n.set[name] }

func (n *memberNames) id() string {
	if n == nil {
		return ""
	}
	return n.key
}

// IsTemplateRun reports whether method name of the host value hv executes a
// template; [Marshal.RunTemplate] calls it.
func IsTemplateRun(hv any, name string) bool {
	if name != "Execute" && name != "ExecuteTemplate" {
		return false
	}
	switch hv.(type) {
	case *texttemplate.Template, *template.Template:
		return true
	}
	return false
}

// TemplatePrint is the name of the function [Marshal.RunTemplate] puts at
// the end of every printing pipeline.
const TemplatePrint = "minigo_print"

// RunTemplate runs call, a call of a method [IsTemplateRun] accepts, so that
// the script values it converts evaluate the methods hv's templates name and
// no others. h.Print turns a value about to be printed into what Go prints:
// the template holds a stand-in for a script struct, which has neither its
// String method nor its unexported fields.
//
// The returned function respells an error of the run.
func (m *Marshal) RunTemplate(hv any, h TemplateHooks, call func()) func(error) error {
	names, calls := templateNames(hv)
	funcs := texttemplate.FuncMap{TemplatePrint: h.Print}
	for _, c := range calls {
		c.addTo(funcs, m, h)
	}
	switch t := hv.(type) {
	case *texttemplate.Template:
		if t != nil {
			t.Funcs(funcs)
		}
	case *template.Template:
		if t != nil {
			t.Funcs(funcs)
		}
	}
	st, _ := callScopes.LoadOrStore(m.callGid(), &callScopeStack{})
	s := st.(*callScopeStack)
	s.mu.Lock()
	s.next = names
	s.mu.Unlock()
	defer names.release()
	call()
	return func(err error) error { return templateError(err, calls) }
}

// ScriptOrig returns the script value that x, a value a host call of this
// goroutine was given, stands for.
func (m *Marshal) ScriptOrig(x reflect.Value) (runtime.Value, bool) {
	for x.IsValid() && x.Kind() == reflect.Interface {
		x = x.Elem()
	}
	if !x.IsValid() || !x.CanInterface() {
		return nil, false
	}
	if v, ok := scriptNil(x); ok {
		return v, true
	}
	if v, ok := StructOrig(x.Interface()); ok {
		return v, true
	}
	if e := m.projectedVal(x); e != nil {
		return e.sv, true
	}
	switch p := x.Interface().(type) {
	case scriptScalar:
		return p.script(), true
	case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
		return p, true
	}
	return nil, false
}

// templateNames collects the names from hv and its associated templates, and
// their calls of methods with arguments.
func templateNames(hv any) (*memberNames, []templateCall) {
	var calls []templateCall
	n := &memberNames{set: map[string]bool{}}
	var trees []*parse.Tree
	switch t := hv.(type) {
	case *texttemplate.Template:
		if t != nil {
			trees = append(trees, t.Tree)
			for _, a := range t.Templates() {
				trees = append(trees, a.Tree)
			}
		}
	case *template.Template:
		if t != nil {
			trees = append(trees, t.Tree)
			for _, a := range t.Templates() {
				trees = append(trees, a.Tree)
			}
		}
	}
	for _, t := range trees {
		if t != nil {
			r := readTree(t)
			n.add(r.names)
			calls = append(calls, r.calls...)
		}
	}
	names := make([]string, 0, len(n.set))
	for name := range n.set {
		names = append(names, name)
	}
	sort.Strings(names)
	n.key = "." + strings.Join(names, ".")
	return n, calls
}

// treeFacts is what [readTree] finds in a tree.
type treeFacts struct {
	names []string
	calls []templateCall
}

// readTrees holds the names of each parse tree that a run has prepared.
// Every run prepares all its trees before it starts, so no tree is written,
// or read, here while a goroutine executes it; html/template rewrites the
// trees itself during their first execution.
var (
	treeMu    sync.Mutex
	readTrees = map[weak.Pointer[parse.Tree]]treeFacts{}
)

// readTree returns the names t spells and, the first time, makes its
// pipelines print through [TemplatePrint] and rewrites its calls of methods
// with arguments.
func readTree(t *parse.Tree) treeFacts {
	treeMu.Lock()
	defer treeMu.Unlock()
	w := weak.Make(t)
	if facts, ok := readTrees[w]; ok {
		return facts
	}
	r := treeReader{tree: t}
	r.node(t.Root)
	readTrees[w] = r.treeFacts
	goruntime.AddCleanup(t, forgetTree, w)
	return r.treeFacts
}

func forgetTree(w weak.Pointer[parse.Tree]) {
	treeMu.Lock()
	defer treeMu.Unlock()
	delete(readTrees, w)
}

func (n *memberNames) add(names []string) {
	for _, name := range names {
		n.set[name] = true
	}
}

// treeReader walks one parse tree.
type treeReader struct {
	tree *parse.Tree
	treeFacts
}

func (n *treeReader) add(names []string) { n.names = append(n.names, names...) }

func (n *treeReader) node(x parse.Node) {
	if x == nil || reflect.ValueOf(x).IsNil() {
		return
	}
	switch x := x.(type) {
	case *parse.ListNode:
		for _, c := range x.Nodes {
			n.node(c)
		}
	case *parse.ActionNode:
		n.node(x.Pipe)
		if len(x.Pipe.Decl) == 0 {
			n.printThrough(x.Pipe)
		}
	case *parse.TemplateNode:
		n.node(x.Pipe)
	case *parse.IfNode:
		n.branch(&x.BranchNode)
	case *parse.RangeNode:
		n.branch(&x.BranchNode)
	case *parse.WithNode:
		n.branch(&x.BranchNode)
	case *parse.PipeNode:
		for i, c := range x.Cmds {
			n.node(c)
			n.rewriteCall(c, i > 0)
		}
	case *parse.CommandNode:
		for _, a := range x.Args {
			n.node(a)
		}
	case *parse.FieldNode:
		n.add(x.Ident)
	case *parse.VariableNode:
		n.add(x.Ident[1:])
	case *parse.ChainNode:
		n.node(x.Node)
		n.add(x.Field)
	}
}

func (n *treeReader) branch(b *parse.BranchNode) {
	n.node(b.Pipe)
	n.node(b.List)
	n.node(b.ElseList)
}

// printThrough appends the print function to p. The functions that escape
// text must stay last in html/template, and return text anyway.
func (n *treeReader) printThrough(p *parse.PipeNode) {
	last := p.Cmds[len(p.Cmds)-1]
	if id, ok := last.Args[0].(*parse.IdentifierNode); ok {
		switch id.Ident {
		case "html", "js", "urlquery", TemplatePrint:
			return
		}
	}
	id := parse.NewIdentifier(TemplatePrint).SetPos(last.Pos).SetTree(n.tree)
	p.Cmds = append(p.Cmds, &parse.CommandNode{NodeType: parse.NodeCommand, Pos: last.Pos, Args: []parse.Node{id}})
}
