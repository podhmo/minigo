package hostbridge

import (
	"errors"
	"fmt"
	"go/ast"
	"math"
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
// looks at the receiver first: {{minigo_call_7 . 1 2}}.

// templateCallPrefix starts the names of those functions. The number after
// it finds the call again in the text of an error.
const templateCallPrefix = "minigo_call_"

// templateFunc is the function that makes a script function callable:
// {{call .F 1}} becomes {{call (minigo_func .F) 1}}.
const templateFunc = "minigo_func"

// templateCall is one rewritten command.
type templateCall struct {
	fn   string // the name of the function
	text string // the command's function as the template spells it: .User.Add
	name string // the method
	// number marks the arguments that are number literals.
	number map[int]bool
}

// TemplateHooks are the operations of the VM a running template needs.
type TemplateHooks struct {
	// Print turns a value about to be printed into what Go prints.
	Print func(reflect.Value) (reflect.Value, error)
	// Method finds method name of the script value x as a host function.
	// found is false when x has no such method.
	Method func(x runtime.Value, name string) (fn reflect.Value, found bool, err error)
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
		fn:     templateCallPrefix + strconv.Itoa(templateCalls),
		text:   c.Args[0].String(),
		name:   name,
		number: map[int]bool{},
	}
	for i, a := range c.Args[1:] {
		_, call.number[i] = a.(*parse.NumberNode)
	}
	id := parse.NewIdentifier(call.fn).SetPos(c.Args[0].Position()).SetTree(n.tree)
	c.Pos = c.Args[0].Position()
	c.Args = append([]parse.Node{id, recv}, c.Args[1:]...)
	n.calls = append(n.calls, call)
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

// function is the host function the rewritten command calls. It evaluates
// recv.name(args...) as text/template does.
func (c templateCall) function(m *Marshal, h TemplateHooks) any {
	if c.fn == templateFunc {
		return h.callable
	}
	return func(recv reflect.Value, args ...reflect.Value) (reflect.Value, error) {
		if x, ok := m.ScriptOrig(recv); ok {
			fn, found, err := h.Method(x, c.name)
			if err != nil {
				return reflect.Value{}, err
			}
			if found {
				return c.call(fn, args)
			}
		}
		return c.callHost(recv, args)
	}
}

func (c templateCall) callHost(recv reflect.Value, args []reflect.Value) (reflect.Value, error) {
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
		return c.call(fn, args)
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

// call calls fn with args converted to its parameters.
func (c templateCall) call(fn reflect.Value, args []reflect.Value) (reflect.Value, error) {
	t := fn.Type()
	fixed := t.NumIn()
	if t.IsVariadic() {
		if fixed--; len(args) < fixed {
			return reflect.Value{}, plainTemplateErrorf("wrong number of args for %s: want at least %d got %d", c.name, fixed, len(args))
		}
	} else if len(args) != fixed {
		return reflect.Value{}, plainTemplateErrorf("wrong number of args for %s: want %d got %d", c.name, fixed, len(args))
	}
	if n := t.NumOut(); n != 1 && (n != 2 || t.Out(1) != ErrorType) {
		return reflect.Value{}, plainTemplateErrorf("can't call method/function %q with %d results", c.name, n)
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		pt := t.In(min(i, t.NumIn()-1))
		if i >= fixed {
			pt = pt.Elem()
		}
		v, err := templateArg(a, pt, c.number[i])
		if err != nil {
			return reflect.Value{}, err
		}
		in[i] = v
	}
	out := fn.Call(in)
	if len(out) == 2 && !out[1].IsNil() {
		return out[0], out[1].Interface().(error)
	}
	return out[0], nil
}

// templateArg converts the argument v to the parameter type t. A number
// literal arrives as an int, a float64 or a complex128 and converts like a
// constant.
func templateArg(v reflect.Value, t reflect.Type, number bool) (reflect.Value, error) {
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
	if number {
		if c, ok := numberArg(v, t); ok {
			return c, nil
		}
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

// numberArg converts a number literal to the numeric type t.
func numberArg(v reflect.Value, t reflect.Type) (reflect.Value, bool) {
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
	default:
		return reflect.Value{}, false
	}
	switch v.Kind() {
	case reflect.Int, reflect.Float64:
	default:
		return reflect.Value{}, false
	}
	c := v.Convert(t)
	if v.CanFloat() && !c.CanFloat() && v.Float() != math.Trunc(v.Float()) || v.CanInt() && v.Int() < 0 && c.CanUint() {
		return reflect.Value{}, false
	}
	return c, true // a literal too large for t wraps around, as in the template engine
}

// templateError spells the error err of a run as the template would without
// the rewritten calls.
func templateError(err error, calls []templateCall) error {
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
		if !strings.HasPrefix(text[at+1:], c.fn+" ") && !strings.HasPrefix(text[at+1:], c.fn+"...") {
			continue
		}
		mark := ">: error calling " + c.fn + ": "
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
