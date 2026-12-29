package hostbridge

import (
	"errors"
	"fmt"
	"go/ast"
	"reflect"
	"strconv"
	"strings"
	texttemplate "text/template"
	"text/template/parse"

	"github.com/podhmo/minigo/internal/runtime"
)

// A template calls a method with arguments, {{.Add 1 2}}, on the value it
// finds at run time. The stand-in of a script value has no methods, so the
// tree reader turns every such command into the call of a function that
// calls the method that another one finds first:
// {{minigo_call_7 (minigo_call_7_of .) 1 2}}. The engine evaluates no
// argument of a call it refuses.

// templateCallPrefix starts the names of those functions. The number after
// it finds the call again in the text of an error.
const templateCallPrefix = "minigo_call_"

// templateFind ends the name of the function that finds the method.
const templateFind = "_of"

// templateFunc is the function that makes a script function callable:
// {{call .F 1}} becomes {{call (minigo_func .F) 1}}.
const templateFunc = "minigo_func"

// templateCall is one rewritten command.
type templateCall struct {
	fn   string // the name of the function
	text string // the command's function as the template spells it: .User.Add
	name string // the method
	args int    // the number of arguments, with a piped one
	tree *parse.Tree
	// literals are the arguments that are literals. They take the type of
	// the parameter, so they stay out of the pipeline.
	literals map[int]parse.Node
	// at are the nodes an error about an argument names, nil for the call.
	at []parse.Node
}

// boundMethod is the method a rewritten command calls.
type boundMethod struct{ fn reflect.Value }

// TemplateHooks are the operations of the VM a running template needs.
type TemplateHooks struct {
	// Print turns a value about to be printed into what Go prints.
	Print func(reflect.Value) (reflect.Value, error)
	// Method finds method name of the script value x as a host function.
	// found is false when x has no such method.
	Method func(x runtime.Value, name string) (fn reflect.Value, found bool, err error)
	// HostMethod is the method name of a host value.
	HostMethod func(recv reflect.Value, name string) reflect.Value
	// Func returns the host function that calls the script function x.
	Func func(x runtime.Value) (reflect.Value, error)
}

// callable is the function [templateFunc] names.
func (h TemplateHooks) callable(v reflect.Value) (reflect.Value, error) {
	if x := scriptFunc(v); x != nil {
		return h.Func(x)
	}
	return v, nil
}

// scriptFunc returns the script function v holds, nil for any other value.
func scriptFunc(v reflect.Value) runtime.Value {
	if !v.IsValid() || !v.CanInterface() {
		return nil
	}
	switch x := v.Interface().(type) {
	case *runtime.Function:
		return x
	case *runtime.Closure:
		return x
	case *runtime.BoundMethod:
		return x
	}
	return nil
}

// MethodValue reports the use of a method that needs arguments without any:
// a template has no method values.
func MethodValue(v reflect.Value) error {
	m, ok := scriptFunc(v).(*runtime.BoundMethod)
	if !ok || m.Fn == nil || m.Fn.Decl == nil {
		return nil
	}
	params := m.Fn.Decl.Type.Params
	n := params.NumFields()
	if n == 0 {
		return nil
	}
	want := strconv.Itoa(n)
	if _, variadic := params.List[len(params.List)-1].Type.(*ast.Ellipsis); variadic {
		want = "at least " + strconv.Itoa(n-1)
	}
	return fmt.Errorf("wrong number of args for %s: want %s got 0", m.Fn.Decl.Name.Name, want)
}

// rewriteCall makes c the call of a method with arguments. piped is true
// when c takes the value of the command before it.
func (n *treeReader) rewriteCall(c *parse.CommandNode, piped bool) {
	if id, ok := c.Args[0].(*parse.IdentifierNode); ok && id.Ident == "call" && len(c.Args) > 1 {
		pos := c.Args[1].Position()
		fn := parse.NewIdentifier(templateFunc).SetPos(pos).SetTree(n.tree)
		pipe := &parse.PipeNode{NodeType: parse.NodePipe, Pos: pos, Cmds: []*parse.CommandNode{
			{NodeType: parse.NodeCommand, Pos: pos, Args: []parse.Node{fn, c.Args[1]}},
		}}
		n.calls = append(n.calls, templateCall{fn: templateFunc, text: c.Args[1].String()})
		c.Args[1] = pipe
		return
	}
	if len(c.Args) == 1 && !piped {
		return
	}
	var recv parse.Node
	var name string
	switch x := c.Args[0].(type) {
	case *parse.FieldNode:
		last := len(x.Ident) - 1
		name = x.Ident[last]
		if recv = (&parse.DotNode{NodeType: parse.NodeDot, Pos: x.Pos}); last > 0 {
			f := x.Copy().(*parse.FieldNode)
			f.Ident = f.Ident[:last]
			recv = f
		}
	case *parse.VariableNode:
		last := len(x.Ident) - 1
		if last == 0 {
			return
		}
		name = x.Ident[last]
		v := x.Copy().(*parse.VariableNode)
		v.Ident = v.Ident[:last]
		recv = v
	case *parse.ChainNode:
		last := len(x.Field) - 1
		name = x.Field[last]
		if recv = x.Node; last > 0 {
			f := x.Copy().(*parse.ChainNode)
			f.Field = f.Field[:last]
			recv = f
		}
	default:
		return
	}
	templateCalls++
	call := templateCall{
		fn:       templateCallPrefix + strconv.Itoa(templateCalls),
		text:     c.Args[0].String(),
		name:     name,
		args:     len(c.Args) - 1,
		tree:     n.tree,
		literals: map[int]parse.Node{},
	}
	if piped {
		call.args++
	}
	pos := c.Args[0].Position()
	for i, a := range c.Args[1:] {
		call.at = append(call.at, errorNode(a))
		switch a.(type) {
		case *parse.NumberNode, *parse.StringNode, *parse.BoolNode, *parse.NilNode:
			call.literals[i] = a
			c.Args[i+1] = &parse.BoolNode{NodeType: parse.NodeBool, Pos: a.Position()}
		}
	}
	find := &parse.PipeNode{NodeType: parse.NodePipe, Pos: pos, Cmds: []*parse.CommandNode{{
		NodeType: parse.NodeCommand, Pos: pos,
		Args: []parse.Node{parse.NewIdentifier(call.fn + templateFind).SetPos(pos).SetTree(n.tree), recv},
	}}}
	id := parse.NewIdentifier(call.fn).SetPos(pos).SetTree(n.tree)
	c.Pos = pos
	c.Args = append([]parse.Node{id, find}, c.Args[1:]...)
	n.calls = append(n.calls, call)
}

// errorNode returns the node that an error about the value of the argument n
// names, nil when it depends on the run.
func errorNode(n parse.Node) parse.Node {
	switch x := n.(type) {
	case *parse.PipeNode:
		if len(x.Cmds) == 1 && len(x.Cmds[0].Args) == 1 {
			return errorNode(x.Cmds[0].Args[0])
		}
		return nil
	case *parse.ChainNode, *parse.IdentifierNode:
		return nil
	}
	return n
}

// templateCalls numbers the calls. treeMu guards it.
var templateCalls int

// plainTemplateError is an error of the template engine itself, which it
// reports without naming a function.
type plainTemplateError string

func (e plainTemplateError) Error() string { return string(e) }

func plainTemplateErrorf(format string, args ...any) error {
	return plainTemplateError(fmt.Sprintf(format, args...))
}

// addTo adds the functions the rewritten command calls to funcs. They
// evaluate recv.name(args...) as text/template does.
func (c templateCall) addTo(funcs texttemplate.FuncMap, m *Marshal, h TemplateHooks) {
	if c.fn == templateFunc {
		funcs[c.fn] = h.callable
		return
	}
	funcs[c.fn+templateFind] = func(recv reflect.Value) (*boundMethod, error) {
		fn, err := c.find(recv, m, h)
		if err != nil {
			return nil, err
		}
		return &boundMethod{fn}, c.check(fn.Type())
	}
	funcs[c.fn] = func(b *boundMethod, args ...reflect.Value) (reflect.Value, error) { return c.call(b.fn, args) }
}

// find returns the method of recv the command calls.
func (c templateCall) find(recv reflect.Value, m *Marshal, h TemplateHooks) (reflect.Value, error) {
	if x, ok := m.ScriptOrig(recv); ok {
		if fn, found, err := h.Method(x, c.name); found || err != nil {
			return fn, err
		}
	}
	return c.findHost(recv, h)
}

func (c templateCall) findHost(recv reflect.Value, h TemplateHooks) (reflect.Value, error) {
	if !recv.IsValid() {
		return reflect.Value{}, plainTemplateErrorf("nil data; no entry for key %q", c.name)
	}
	if recv.Kind() == reflect.Interface && !recv.IsNil() {
		recv = recv.Elem()
	}
	typ, isNil := recv.Type(), false
	for recv.Kind() == reflect.Pointer || recv.Kind() == reflect.Interface {
		if isNil = recv.IsNil(); isNil || recv.Kind() == reflect.Pointer && recv.Type().NumMethod() > 0 {
			break
		}
		recv = recv.Elem()
	}
	if recv.Kind() == reflect.Interface && isNil {
		return reflect.Value{}, plainTemplateErrorf("nil pointer evaluating %s.%s", typ, c.name)
	}
	ptr := recv
	if ptr.Kind() != reflect.Pointer && ptr.CanAddr() {
		ptr = ptr.Addr()
	}
	if fn := ptr.MethodByName(c.name); fn.IsValid() {
		return h.HostMethod(ptr, c.name), nil
	}
	if isNil {
		return reflect.Value{}, plainTemplateErrorf("nil pointer evaluating %s.%s", typ, c.name)
	}
	recv = reflect.Indirect(recv)
	switch recv.Kind() {
	case reflect.Struct:
		if f, ok := recv.Type().FieldByName(c.name); ok && f.IsExported() {
			return reflect.Value{}, plainTemplateErrorf("%s has arguments but cannot be invoked as function", c.name)
		}
	case reflect.Map:
		if reflect.TypeFor[string]().AssignableTo(recv.Type().Key()) {
			return reflect.Value{}, plainTemplateErrorf("%s is not a method but has arguments", c.name)
		}
	}
	return reflect.Value{}, plainTemplateErrorf("can't evaluate field %s in type %s", c.name, typ)
}

// check reports what text/template refuses about a call of a method of type t
// before it evaluates the arguments.
func (c templateCall) check(t reflect.Type) error {
	fixed := t.NumIn()
	if t.IsVariadic() {
		if fixed--; c.args < fixed {
			return plainTemplateErrorf("wrong number of args for %s: want at least %d got %d", c.name, fixed, c.args)
		}
	} else if c.args != fixed {
		return plainTemplateErrorf("wrong number of args for %s: want %d got %d", c.name, fixed, c.args)
	}
	if n := t.NumOut(); n != 1 && (n != 2 || t.Out(1) != ErrorType) {
		return plainTemplateErrorf("can't call method/function %q with %d results", c.name, n)
	}
	return nil
}

// call calls fn, which passed check, with args converted to its parameters.
func (c templateCall) call(fn reflect.Value, args []reflect.Value) (reflect.Value, error) {
	t := fn.Type()
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		pt := t.In(min(i, t.NumIn()-1))
		if t.IsVariadic() && i >= t.NumIn()-1 {
			pt = pt.Elem()
		}
		var err error
		if lit := c.literals[i]; lit != nil {
			in[i], err = c.literal(lit, pt)
		} else {
			in[i], err = templateArg(a, pt)
			// the engine is still at the last argument when it takes the piped one
			if n := min(i, len(c.at)-1); err != nil && n >= 0 && c.at[n] != nil {
				err = &argumentError{tree: c.tree, node: c.at[n], text: err.Error()}
			}
		}
		if err != nil {
			return reflect.Value{}, err
		}
	}
	out := fn.Call(in)
	if len(out) == 2 && !out[1].IsNil() {
		return out[0], out[1].Interface().(error)
	}
	return out[0], nil
}

// templateArg converts the argument v to the parameter type t.
func templateArg(v reflect.Value, t reflect.Type) (reflect.Value, error) {
	for v.IsValid() && v.Kind() == reflect.Interface && !v.IsNil() {
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() == reflect.Interface {
		switch t.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			return reflect.Zero(t), nil
		}
		return reflect.Value{}, plainTemplateErrorf("invalid value; expected %s", t)
	}
	switch {
	case v.Type().AssignableTo(t):
		return v, nil
	case v.Kind() == reflect.Pointer && v.Type().Elem().AssignableTo(t):
		if v.IsNil() {
			return reflect.Value{}, plainTemplateErrorf("dereference of nil pointer of type %s", t)
		}
		return v.Elem(), nil
	case reflect.PointerTo(v.Type()).AssignableTo(t) && v.CanAddr():
		return v.Addr(), nil
	}
	return reflect.Value{}, plainTemplateErrorf("wrong type for value; expected %s; got %s", t, v.Type())
}

// argumentError is what the template engine says about an argument. It names
// the argument, not the call.
type argumentError struct {
	tree *parse.Tree
	node parse.Node
	text string
}

func (e *argumentError) Error() string {
	location, context := e.tree.ErrorContext(e.node)
	return fmt.Sprintf("template: %s: executing %q at <%s>: %s", location, e.tree.Name, context, e.text)
}

// literal returns the value the literal n has as an argument of type t: a
// number too large for t wraps around, as in the template engine.
func (c templateCall) literal(n parse.Node, t reflect.Type) (reflect.Value, error) {
	fail := func(format string, args ...any) (reflect.Value, error) {
		return reflect.Value{}, &argumentError{tree: c.tree, node: n, text: fmt.Sprintf(format, args...)}
	}
	if _, isNil := n.(*parse.NilNode); isNil {
		if zero, err := templateArg(reflect.Value{}, t); err == nil {
			return zero, nil
		}
		return fail("cannot assign nil to %s", t)
	}
	num, _ := n.(*parse.NumberNode)
	v := reflect.New(t).Elem()
	ok, want := false, ""
	switch t.Kind() {
	case reflect.Bool:
		var b *parse.BoolNode
		if b, ok = n.(*parse.BoolNode); ok {
			v.SetBool(b.True)
		}
		want = "bool"
	case reflect.String:
		var s *parse.StringNode
		if s, ok = n.(*parse.StringNode); ok {
			v.SetString(s.Text)
		}
		want = "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if ok = num != nil && num.IsInt; ok {
			v.SetInt(num.Int64)
		}
		want = "integer"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if ok = num != nil && num.IsUint; ok {
			v.SetUint(num.Uint64)
		}
		want = "unsigned integer"
	case reflect.Float32, reflect.Float64:
		if ok = num != nil && num.IsFloat; ok {
			v.SetFloat(num.Float64)
		}
		want = "float"
	case reflect.Complex64, reflect.Complex128:
		if ok = num != nil && num.IsComplex; ok {
			v.SetComplex(num.Complex128)
		}
		want = "complex"
	case reflect.Interface:
		if t.NumMethod() > 0 {
			return fail("can't handle %s for arg of type %s", n, t)
		}
		x, problem := idealLiteral(n)
		if problem != "" {
			return fail("%s", problem)
		}
		v.Set(reflect.ValueOf(x))
		return v, nil
	case reflect.Struct:
		if t != reflect.TypeFor[reflect.Value]() {
			return fail("can't handle %s for arg of type %s", n, t)
		}
		x, problem := idealLiteral(n)
		if problem != "" {
			return fail("%s", problem)
		}
		return reflect.ValueOf(reflect.ValueOf(x)), nil
	default:
		return fail("can't handle %s for arg of type %s", n, t)
	}
	if !ok {
		return fail("expected %s; found %s", want, n)
	}
	return v, nil
}

// idealLiteral returns the value of a literal that nothing gives a type.
func idealLiteral(n parse.Node) (x any, problem string) {
	switch n := n.(type) {
	case *parse.BoolNode:
		return n.True, ""
	case *parse.StringNode:
		return n.Text, ""
	case *parse.NumberNode:
		isRune := strings.HasPrefix(n.Text, "'")
		isHex := len(n.Text) > 2 && n.Text[0] == '0' && (n.Text[1] == 'x' || n.Text[1] == 'X') && !strings.ContainsAny(n.Text, "pP")
		switch {
		case n.IsComplex:
			return n.Complex128, ""
		case n.IsFloat && !isHex && !isRune && strings.ContainsAny(n.Text, ".eEpP"):
			return n.Float64, ""
		case n.IsInt && int64(int(n.Int64)) == n.Int64:
			return int(n.Int64), ""
		}
		return nil, n.Text + " overflows int"
	}
	return nil, "unexpected literal"
}

// templateError spells the error err of a run as the template would without
// the rewritten calls.
func templateError(err error, calls []templateCall) error {
	if lit := (*argumentError)(nil); errors.As(err, &lit) {
		return respelled(err, lit.Error())
	}
	text := err.Error()
	if strings.Contains(text, templateFunc) {
		for _, c := range calls {
			text = strings.ReplaceAll(text, "("+templateFunc+" "+c.text+")", c.text)
		}
		return respelled(err, text)
	}
	at := strings.Index(text, "<"+templateCallPrefix)
	if at < 0 {
		return err
	}
	for _, c := range calls {
		fn := c.fn
		if strings.HasPrefix(text[at+1:], fn+templateFind) {
			fn += templateFind
		}
		if !strings.HasPrefix(text[at+1:], fn+" ") && !strings.HasPrefix(text[at+1:], fn+"...") {
			continue
		}
		mark := ">: error calling " + fn + ": "
		end := strings.Index(text[at:], mark)
		if end < 0 {
			return err
		}
		reason := ">: error calling " + c.name + ": "
		if errors.As(err, new(plainTemplateError)) {
			reason = ">: "
		}
		text = text[:at] + "<" + c.text + reason + text[at+end+len(mark):]
		return respelled(err, text)
	}
	return err
}

func respelled(err error, text string) error {
	var ee texttemplate.ExecError
	if errors.As(err, &ee) {
		return texttemplate.ExecError{Name: ee.Name, Err: &respelledError{text: text, err: ee.Err}}
	}
	return &respelledError{text: text, err: err}
}

// respelledError is err with another text.
type respelledError struct {
	text string
	err  error
}

func (e *respelledError) Error() string { return e.text }
func (e *respelledError) Unwrap() error { return e.err }
