package hostbridge

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/podhmo/minigo/internal/runtime"
)

var contextType = reflect.TypeFor[context.Context]()

// scriptContext lets host code use a script value that implements
// context.Context, such as a struct that embeds a context and overrides
// Value. Its methods can run on another goroutine: a context derived from
// this one waits there for Done.
type scriptContext struct {
	vc     runtime.MemberCaller
	anchor func(runtime.MemberCaller) runtime.MemberCaller
	recv   runtime.Value

	mu   sync.Mutex
	done <-chan struct{} // what Done returned last
}

// ScriptContext returns v as a host context when v is a script value with
// the methods of context.Context. anchor returns the caller to use for a
// call from another goroutine.
func ScriptContext(vc runtime.MemberCaller, anchor func(runtime.MemberCaller) runtime.MemberCaller, v runtime.Value) (context.Context, bool) {
	if vc == nil {
		return nil, false
	}
	switch v.(type) {
	case *runtime.Struct, *runtime.Named, *runtime.Slice, *runtime.Map,
		*runtime.Cell, *runtime.FieldRef, *runtime.IndexRef:
	default:
		return nil, false
	}
	for i := range contextType.NumMethod() {
		if !runtime.HasIfaceMethod(vc, v, contextType.Method(i).Name) {
			return nil, false
		}
	}
	return &scriptContext{vc: vc, anchor: anchor, recv: v}, true
}

// ScriptValue returns the script value the context stands for.
func (c *scriptContext) ScriptValue() runtime.Value { return c.recv }

// call calls a method and returns its results. A panic of the script goes
// on as one of the host call. The results are nil when the process of the
// script has ended: a derived context can still wait for this one on a
// goroutine of package context, where a panic would end the host program.
func (c *scriptContext) call(name string, args ...runtime.Value) []runtime.Value {
	vc := c.vc
	if c.anchor != nil {
		vc = c.anchor(vc)
	}
	m, ok := runtime.StrictIfaceMember(vc, c.recv, name)
	if !ok || m == nil || m == runtime.NIL {
		panic(errors.New("runtime error: invalid memory address or nil pointer dereference"))
	}
	r, err := vc.Call(m, args)
	if err != nil {
		if p, ok := vc.(runtime.ProcessCaller); ok && p.ProcessEnded() {
			return nil
		}
		panic(err)
	}
	if t, ok := r.(*runtime.Tuple); ok {
		return t.Elems
	}
	return []runtime.Value{r}
}

func (c *scriptContext) Deadline() (deadline time.Time, ok bool) {
	rs := c.call("Deadline")
	if len(rs) != 2 {
		return time.Time{}, false
	}
	deadline, _ = GoNative(rs[0]).(time.Time)
	return deadline, boolOut(rs, 1)
}

func (c *scriptContext) Done() <-chan struct{} {
	rs := c.call("Done")
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(rs) != 0 {
		c.done = hostDone(rs[0])
	}
	return c.done
}

// hostDone returns the script value x, a channel, as a host channel.
func hostDone(x runtime.Value) <-chan struct{} {
	switch x := runtime.Unwrap(x).(type) {
	case *runtime.GoValue:
		switch ch := x.V.(type) {
		case <-chan struct{}:
			return ch
		case chan struct{}:
			return ch
		}
	case *runtime.Chan:
		if x.C != nil {
			return followDone(x)
		}
	}
	return nil
}

// doneChans maps a script channel to the host channel that follows it, so
// that contexts derived from one parent share a goroutine.
var doneChans sync.Map

// followDone returns a host channel that closes when the script channel ch
// does.
func followDone(ch *runtime.Chan) <-chan struct{} {
	done := make(chan struct{})
	if other, ok := doneChans.LoadOrStore(ch.C, done); ok {
		return other.(chan struct{})
	}
	go func() {
		<-ch.C
		close(done)
		doneChans.Delete(ch.C)
	}()
	return done
}

// Err returns context.Canceled when the process that could tell has ended:
// package context asks once Done is closed.
func (c *scriptContext) Err() error {
	rs := c.call("Err")
	if len(rs) == 0 {
		return context.Canceled
	}
	if isNilResult(rs[0]) {
		return nil
	}
	return HostErrOf(c.vc, rs[0])
}

// Value takes the key in the form [runtime.OpaqueKey] gives the keys of
// script code, or one of package context's own.
func (c *scriptContext) Value(key any) any {
	k, isScript := runtime.OpaqueKeyOrig(key)
	if !isScript {
		if isScript = isScriptValue(key); isScript {
			k = key
		} else {
			k = &runtime.GoValue{V: key}
		}
	}
	rs := c.call("Value", k)
	if len(rs) == 0 {
		return nil
	}
	x := rs[0]
	if isNilResult(x) {
		return nil
	}
	if gv, ok := x.(*runtime.GoValue); ok && !isScript {
		return gv.V
	}
	return x
}

// isScriptValue reports whether x is a value of the interpreter rather than
// one of host code.
func isScriptValue(x any) bool {
	switch x.(type) {
	case nil, bool, string, int64, float64, complex128:
		return true
	}
	t := reflect.TypeOf(x)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.PkgPath() == reflect.TypeFor[runtime.GoValue]().PkgPath()
}

func isNilResult(x runtime.Value) bool {
	switch x := runtime.Unwrap(x).(type) {
	case nil, runtime.Nil:
		return true
	case *runtime.IfaceNil:
		return runtime.BoxedNilTyp(x) == nil
	}
	return false
}
