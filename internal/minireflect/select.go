package minireflect

import (
	"fmt"
	"go/ast"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// selectSyms adds SelectCase, SelectDir and its constants to syms. A
// SelectCase is a script struct, so that its fields hold the script's values.
func selectSyms(syms map[string]runtime.Value) {
	dir := &runtime.TypeDef{
		Name:    "reflect.SelectDir",
		Kind:    runtime.KindNamedBasic,
		HostNew: func() any { return reflect.SelectDir(0) },
	}
	syms["SelectDir"] = dir
	for _, d := range []struct {
		name string
		dir  reflect.SelectDir
	}{
		{"SelectSend", reflect.SelectSend}, {"SelectRecv", reflect.SelectRecv}, {"SelectDefault", reflect.SelectDefault},
	} {
		syms[d.name] = &runtime.GoValue{V: d.dir}
	}
	field := func(name, typ string) *ast.Field {
		return &ast.Field{Names: []*ast.Ident{ast.NewIdent(name)}, Type: ast.NewIdent(typ)}
	}
	syms["SelectCase"] = &runtime.TypeDef{
		Name:   "reflect.SelectCase",
		Kind:   runtime.KindStruct,
		Fields: []string{"Dir", "Chan", "Send"},
		Spec: &ast.TypeSpec{
			Name: ast.NewIdent("SelectCase"),
			Type: &ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{
				field("Dir", "SelectDir"), field("Chan", "Value"), field("Send", "Value"),
			}}},
		},
		Binds: map[string]runtime.Value{"SelectDir": dir, "Value": syms["Value"]},
	}
}

// maxSelectCases is the limit that reflect.Select has.
const maxSelectCases = 65536

// select_ implements reflect.Select.
func (e *Env) select_(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.Select needs 1 arg, got %d", len(args))
	}
	var in []runtime.Value
	if s, ok := runtime.Unwrap(args[0]).(*runtime.Slice); ok {
		in = s.Elems()
	}
	if len(in) > maxSelectCases {
		plain("reflect.Select: too many cases (max 65536)")
	}
	cases := make([]reflect.SelectCase, len(in))
	chans := make([]*RValue, len(in))
	hasDefault := false
	for i, x := range in {
		st, ok := runtime.Unwrap(x).(*runtime.Struct)
		if !ok || len(st.Fields) != 3 {
			return nil, fmt.Errorf("reflect.Select: case %d is a %T", i, x)
		}
		dir := reflect.SelectDir(intOf(st.Fields[0]))
		ch, send := asRValue(st.Fields[1]), asRValue(st.Fields[2])
		cases[i].Dir = dir
		switch dir {
		case reflect.SelectDefault:
			if hasDefault {
				plain("reflect.Select: multiple default cases")
			}
			hasDefault = true
			if ch.IsValid() {
				plain("reflect.Select: default case has Chan value")
			}
			if send.IsValid() {
				plain("reflect.Select: default case has Send value")
			}
			continue
		case reflect.SelectSend, reflect.SelectRecv:
		default:
			plain("reflect.Select: invalid Dir")
		}
		if dir == reflect.SelectRecv && send.IsValid() {
			plain("reflect.Select: RecvDir case has Send value")
		}
		if !ch.IsValid() {
			continue // never ready
		}
		ch.mustBeExported("Select")
		if k := ch.Kind(); k != reflect.Chan {
			plain("reflect: call of unknown method on %s Value", ch.kindStr()) // sic
		}
		can := ch.Type().ChanDir()
		if dir == reflect.SelectSend {
			if can&reflect.SendDir == 0 {
				plain("reflect.Select: SendDir case using recv-only channel")
			}
			if !send.IsValid() {
				plain("reflect.Select: SendDir case missing Send value")
			}
			send.mustBeExported("Select")
			if et, st := ch.Type().Elem(), send.Type(); et != nil && st != nil && !st.AssignableTo(et) {
				plain("reflect.Select: value of type %s is not assignable to type %s", st.String(), et.String())
			}
		} else if can&reflect.RecvDir == 0 {
			plain("reflect.Select: RecvDir case using send-only channel")
		}
		chans[i] = ch
		if ch.host() {
			cases[i].Chan = ch.rv
			if dir == reflect.SelectSend {
				rv, err := toHost(send.ifaceVal(), ch.rv.Type().Elem(), e)
				if err != nil {
					trap("reflect.Select: %s", err)
				}
				cases[i].Send = rv
			}
			continue
		}
		c, ok := runtime.Unwrap(ch.get()).(*runtime.Chan)
		if !ok {
			continue // a nil channel
		}
		cases[i].Chan = reflect.ValueOf(c.C)
		if dir == reflect.SelectSend {
			cases[i].Send = reflect.ValueOf(&[]runtime.Value{send.slotVal(e.elemRType(ch.td))}[0]).Elem()
		}
	}
	chosen, recv, ok := reflect.Select(cases)
	got := &RValue{e: e, vc: vc}
	if ch := chans[chosen]; ch != nil && cases[chosen].Dir == reflect.SelectRecv {
		if ch.host() {
			got = e.wrapHost(vc, recv)
		} else {
			var x runtime.Value
			if ok {
				x = recv.Interface()
			}
			got = ch.received(x, ok)
		}
	}
	return &runtime.Tuple{Elems: []runtime.Value{int64(chosen), e.boxValue(got), ok}}, nil
}
