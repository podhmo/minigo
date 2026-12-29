package stdjson

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unsafe"

	"sync/atomic"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
)

// typeStr is the %T speller every engine installs — the same pure
// function each time, so the store races harmlessly, but we still go
// through atomic.Value to keep the race detector quiet when engines
// install concurrently.
var typeStr atomic.Value // func(runtime.Value) string

func typeStrOf(x runtime.Value) string {
	return typeStr.Load().(func(runtime.Value) string)(x)
}

func Install(bind stdlib.Bind, h stdlib.Helpers, ad *stdio.Adapters, ts func(runtime.Value) string, src SourceMembers) {
	typeStr.Store(ts)
	number := numberType(src)
	bind("encoding/json", withOptions(src.Member, map[string]runtime.Value{
		"Number": number,
		// the Marshaler/Unmarshaler interface types — gc dispatches
		// through an interface-holding target (`var i json.Unmarshaler
		// = new(U); json.Unmarshal(data, &i)`), which reaches the same
		// UnmarshalJSON member probe as a concrete pointer.
		"Marshaler": stdlib.InterfaceType[json.Marshaler]("encoding/json.Marshaler"),
		// *json.SyntaxError: the bound decoder returns the host error for
		// malformed input, so `err.(*json.SyntaxError)` asserts on it.
		//lint:ignore SA1019 a script can still name it
		"InvalidUTF8Error": stdlib.HostType("encoding/json.InvalidUTF8Error", func() any { return &json.InvalidUTF8Error{} }),
		//lint:ignore SA1019 a script can still name it
		"UnmarshalFieldError": stdlib.HostType("encoding/json.UnmarshalFieldError", func() any { return &json.UnmarshalFieldError{} }),
		"SyntaxError":         stdlib.HostType("encoding/json.SyntaxError", func() any { return &json.SyntaxError{} }),
		// *json.UnsupportedTypeError: Marshal's unsupported-type failure
		// surfaces the host error, so `err.(*json.UnsupportedTypeError)`
		// and errors.As assert on it.
		"UnsupportedTypeError": stdlib.HostType("encoding/json.UnsupportedTypeError", func() any { return &json.UnsupportedTypeError{} }),
		// *json.UnsupportedValueError: NaN, a cycle, or a map key that
		// cannot name a member.
		"UnsupportedValueError": stdlib.HostType("encoding/json.UnsupportedValueError", func() any { return &json.UnsupportedValueError{} }),
		// *json.MarshalerError: a script MarshalJSON/MarshalText failure
		// surfaces the host error (its Type is a scriptReflectType
		// spelling — a script type has no reflect.Type), so the same
		// assert and errors.As apply.
		"MarshalerError": stdlib.HostType("encoding/json.MarshalerError", func() any { return &json.MarshalerError{} }),
		"Unmarshaler":    stdlib.InterfaceType[json.Unmarshaler]("encoding/json.Unmarshaler"),
		"Encoder":        stdlib.HostType("encoding/json.Encoder", func() any { return &jsonEncoder{enc: json.NewEncoder(io.Discard)} }),
		// NewEncoder boxes a jsonEncoder — the wrapper, not the host
		// *json.Encoder — so Encode takes its raw script arg through
		// goJSON like Marshal (see jsonEncoder.ScriptMethod).
		"NewEncoder": &runtime.BuiltinFunc{Name: "json.NewEncoder", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("json.NewEncoder needs 1 arg, got %d", len(args))
			}
			w, err := ad.AsWriterVM(v, args[0])
			if err != nil {
				return nil, err
			}
			return &runtime.GoValue{V: &jsonEncoder{c: v, enc: json.NewEncoder(w)}}, nil
		}},
		// Decoder/NewDecoder mirror the encoder pair: NewDecoder boxes a
		// jsonDecoder (see its ScriptMethod for the script-arg Decode).
		"Decoder": stdlib.HostType("encoding/json.Decoder", func() any {
			return &jsonDecoder{dec: json.NewDecoder(bytes.NewReader(nil)), number: number}
		}),
		"NewDecoder": &runtime.BuiltinFunc{Name: "json.NewDecoder", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("json.NewDecoder needs 1 arg, got %d", len(args))
			}
			r, err := ad.AsReaderVM(v, args[0])
			if err != nil {
				return nil, err
			}
			return &runtime.GoValue{V: &jsonDecoder{dec: json.NewDecoder(r), number: number}}, nil
		}},
		// *json.InvalidUnmarshalError: a nil or non-pointer target.
		"InvalidUnmarshalError": stdlib.HostType("encoding/json.InvalidUnmarshalError", func() any { return &json.InvalidUnmarshalError{} }),
		// *json.UnmarshalTypeError: a field type mismatch can surface the
		// host error, so `err.(*json.UnmarshalTypeError)` and errors.As
		// assert on it.
		"UnmarshalTypeError": stdlib.HostType("encoding/json.UnmarshalTypeError", func() any { return &json.UnmarshalTypeError{} }),
		// RawMessage carries its host method set (MarshalJSON /
		// UnmarshalJSON), so the nested unmarshaler probe stores raw
		// literals into it.
		"RawMessage": stdlib.HostType("encoding/json.RawMessage", func() any { return json.RawMessage{} }),
		// Token's results: Delim carries its host String method, and Token
		// is an empty interface.
		"Delim": &runtime.TypeDef{Name: "encoding/json.Delim", Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("rune"), HostScalar: json.Delim(0)},
		"Token": &runtime.TypeDef{Name: "encoding/json.Token", Kind: runtime.KindInterface},
		// Marshal/MarshalIndent take raw runtime args — h.fn's hostbridge.GoNative
		// would stringify *runtime.Struct before goJSON can field-map it.
		"Marshal": marshalFunc,
		"MarshalIndent": &runtime.BuiltinFunc{Name: "json.MarshalIndent", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 3 {
				return nil, fmt.Errorf("json.MarshalIndent needs 3 args, got %d", len(args))
			}
			b, err := json.MarshalIndent(goJSON(v, args[0]), stdlib.Str(hostbridge.GoNative(args[1])), stdlib.Str(hostbridge.GoNative(args[2])))
			err = jsonUnwrapErr(err)
			var se *jsonScriptErr
			if errors.As(err, &se) {
				return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal([]byte{}), stdlib.ErrVal(jsonMarshalerErr(v, se))}}, nil
			}
			return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(b), stdlib.ErrVal(err)}}, nil
		}},
		// Two shapes: Unmarshal(data) decodes into the runtime value tree
		// (maps/slices/scalars) and returns it; Unmarshal(data, &v) decodes
		// into the pointer target like the stdlib and returns just error.
		"Unmarshal": &runtime.BuiltinFunc{Name: "json.Unmarshal", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) == 1 {
				var dec any
				err := json.Unmarshal(stdlib.ByteSlice(hostbridge.GoNative(args[0])), &dec)
				return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(jsonDeep(dec, false)), stdlib.ErrVal(err)}}, nil
			}
			if len(args) != 2 {
				return nil, fmt.Errorf("json.Unmarshal needs 1 or 2 args, got %d", len(args))
			}
			// gc: Unmarshal(nil) / Unmarshal(non-pointer T) is an
			// InvalidUnmarshalError before any decoding happens.
			if _, ok := runtime.Deref(args[1]); !ok {
				return stdlib.ErrVal(jsonInvalidTarget(v, args[1])), nil
			}
			data := stdlib.ByteSlice(hostbridge.GoNative(args[0]))
			// gc validates the input up front (checkValid): a syntax
			// error reports before any UnmarshalJSON dispatch. The DOM
			// parse itself runs that validation and always reads number
			// literals with UseNumber semantics so jsonScalar parses the
			// literal exactly.
			node, err := jsonDomParse(data)
			if err != nil {
				return stdlib.ErrVal(err), nil
			}
			return jsonInject(v, data, node, args[1], jsonDecFlags{})
		}},
		"Valid":      h.Fn("json.Valid", func(a []any) (any, error) { return json.Valid(stdlib.ByteSlice(a[0])), nil }, json.Valid),
		"Indent":     indentBind,
		"Compact":    compactBind,
		"HTMLEscape": htmlEscapeBind,
	}))
}

// jsonInject writes the already-decoded dec into the pointer target —
// Unmarshal's post-validation body, shared with Decoder.Decode whose
// data is the one value's literal. A target whose method set offers
// UnmarshalJSON decodes itself — gc's indirect() hands it the raw
// literal instead of walking by shape. The pointer's method set is
// checked, so both value- and pointer-receiver methods qualify.
// gc's indirect() allocates a nil pointer before the call — without it
// the method derefs nil. The member probe runs after the realloc so
// the bound receiver sees the fresh pointee.
// jsonDecFlags carries the decoder-side flags into jsonInject: Number
// is the type of json.Number, kept on `any` targets, when the caller asked
// for UseNumber, else nil; Strict
// rejects keys no declared field claims (DisallowUnknownFields).
type jsonDecFlags struct {
	Number *runtime.TypeDef
	Strict bool
}

func jsonInject(v runtime.VMCaller, data []byte, node *jsonDom, target runtime.Value, flags jsonDecFlags) (runtime.Value, error) {
	return jsonInjectLevel(v, data, node, target, flags, true, 0)
}

// jsonInjectLevel is jsonInject: top marks the slot the caller named,
// where an interface declaration decides decode-vs-descend; the
// pointer-descent recursion passes false because a pointer cell can
// carry a stale interface tag from its `any` assignment while it
// stores the pointee's value. depth bounds the descent — a
// self-referencing pointer chain (a = &a) must error, not exhaust
// the interpreter's stack.
func jsonInjectLevel(v runtime.VMCaller, data []byte, node *jsonDom, target runtime.Value, flags jsonDecFlags, top bool, depth int) (runtime.Value, error) {
	{
		if prior0, _ := runtime.Deref(target); jsonNilish(prior0) {
			if ptd := derefTyp(v.TypeOf(target)); ptd != nil && ptd.Kind == runtime.KindPointer && jsonIsNil(prior0, ptd) {
				if z := jsonAllocPointee(v, ptd); z != nil {
					runtime.SetRef(target, z)
				}
			}
		}
		if m, ok := runtime.IfaceMember(v, target, "UnmarshalJSON"); ok && jsonUnmarshalShape(m) {
			r, cerr := runtime.CallMethod(v, m, []runtime.Value{stdlib.ScriptVal(data)})
			if cerr != nil {
				return nil, cerr
			}
			return jsonErrResult(r), nil
		}
		prior, _ := runtime.Deref(target)
		// a host value boxed by value (json.RawMessage, time.Time) can
		// sit where the member probe cannot name its address, so
		// pointer methods like UnmarshalJSON escape it. gc's indirect reaches
		// them because &r is addressable: mint an address box, call
		// the pointer method on it, then write the pointee back.
		// A value stored under an interface-typed cell skips this: gc
		// decodes into the interface itself (a string literal replaces
		// the time.Time a `var a any` holds), while a pointer inside it
		// (any = &t) is descended into — both land below.
		isIfaceSlot := top && jsonCellIsIface(target)
		if !isIfaceSlot {
			if r, done, err := jsonUnmarshalHostVal(v, data, prior, prior, target); done || err != nil {
				return r, err
			}
		}
		if _, isRef := runtime.Deref(prior); isRef {
			// gc's indirect: an interface descends into a held
			// pointer for any non-null literal — under `null` only
			// when the pointee is itself a pointer — while a plain
			// pointer level descends for non-null only and lets the
			// nil land at this level. depth caps the walk so a
			// self-referencing chain errors instead of exhausting
			// the interpreter stack.
			var descend bool
			if isIfaceSlot {
				descend = domVal(node) != nil || jsonPtrPtrElem(v, prior) != nil
			} else {
				descend = domVal(node) != nil
			}
			if descend {
				if depth >= jsonMaxPointerHops {
					return nil, fmt.Errorf("json: pointer indirection exceeds depth limit (self-referencing value?)")
				}
				return jsonInjectLevel(v, data, node, prior, flags, false, depth+1)
			}
		}
		if isIfaceSlot {
			if it := target.(*runtime.Cell).DeclaredTyp(); domVal(node) != nil && jsonIfaceHasMethods(it) {
				// a method-ful interface holding a non-pointer value:
				// gc refuses the literal outright (NumMethod>0 never
				// reaches value()) — a fmt.Stringer cell does not
				// take a string.
				return stdlib.ErrVal(&json.UnmarshalTypeError{
					Value:  jsonValueName(domVal(node)),
					Type:   scriptTypeOf(v, it, runtime.DisplayName(it)),
					Offset: node.start,
				}), nil
			}
		}
		ectx := &jsonErrCtx{c: v, keepNum: flags.Number, strict: flags.Strict, root: node}
		// decode type: the declared pointee, except an interface-typed
		// cell decodes as the interface itself — TypeOf reports the
		// held value's type (time.Time), where gc replaces the cell's
		// content by the literal's shape.
		decTyp := derefTyp(v.TypeOf(target))
		if isIfaceSlot {
			decTyp = target.(*runtime.Cell).DeclaredTyp()
		}
		if std := decTyp; std != nil && std.Name != "" {
			ectx.strct = jsonBareName(std)
		}
		sv := jsonShape(v, node, decTyp, prior, ectx)
		if n, ok := target.(*runtime.Named); ok && !jsonSameStorage(sv, prior) {
			// a converted pointer: the variable keeps its own type
			st := derefTyp(v.TypeOf(n.V))
			if cell, ok := n.V.(*runtime.Cell); ok && cell.DeclaredTyp() != nil {
				st = cell.DeclaredTyp() // a nil map or slice may have no type of its own
			}
			if st != nil {
				if m, ok := runtime.Unwrap(sv).(*runtime.Map); ok {
					m.Typ = st // the storage has the type st, also when the map is new
					sv = m
				} else if cv, err := v.Convert(st, sv); err == nil {
					sv = cv
				}
			}
		}
		if !jsonSameStorage(sv, prior) && !runtime.SetRef(target, sv) {
			return nil, fmt.Errorf("json: cannot assign to %T", target)
		}
		// Like gc, the shaped value is written even on type errors —
		// successfully-decoded fields land and the reported error is
		// the FIRST in input order, not decode order.
		if ectx.fatal != nil {
			return nil, ectx.fatal
		}
		if len(ectx.callErrs) > 0 {
			// Every candidate — by-shape type errors and script call
			// errors alike — competes by input position; gc reports
			// whichever member the input reached first, not the
			// method's error unconditionally.
			best := -1
			var pickErr error
			var pickCall runtime.Value
			for _, e := range ectx.errs {
				if e.pos >= 0 && (best == -1 || e.pos < best) {
					best, pickErr, pickCall = e.pos, e.err, nil
				}
			}
			for _, ce := range ectx.callErrs {
				if ce.pos >= 0 && (best == -1 || ce.pos < best) {
					best, pickErr, pickCall = ce.pos, nil, ce.ev
				}
			}
			if pickCall != nil {
				return pickCall, nil
			}
			if pickErr != nil {
				return stdlib.ErrVal(pickErr), nil
			}
			// no path resolved — the first-recorded call error
			// stands, matching decode order.
			return ectx.callErrs[0].ev, nil
		}
		return stdlib.ErrVal(jsonInputErr(ectx.errs)), nil
	}
}

// jsonSeen marks a container pointer on the current marshal path —
// gc's ptrSeen equivalent. A repeat visit means a reference cycle.

// jsonMarshalerErr renders gc's MarshalerError text for a script
// MarshalJSON/MarshalText failure — `json: error calling MarshalJSON
// for type *T: <err>` (gc's encoder always invokes through an
// address, so the named type spells *T even for a value receiver).
func jsonMarshalerErr(c runtime.TypeMemberCaller, se *jsonScriptErr) error {
	var pt *runtime.TypeDef
	name := "unknown"
	if vt := c.TypeOf(se.operand); vt != nil {
		if vt = derefTyp(vt); vt != nil {
			pt = &runtime.TypeDef{Kind: runtime.KindPointer, Elem: vt}
		}
		name = "*" + runtime.DisplayName(vt)
	}
	// the script error stays the cause — errors.Is/As reach it like
	// MarshalerError's Unwrap.
	me := &json.MarshalerError{Type: scriptTypeOf(c, pt, name), Err: hostbridge.HostErrOf(c, se.sv)}
	if se.method == "MarshalJSON" {
		return me
	}
	// sourceFunc is unexported and an empty one reports "MarshalJSON",
	// so a MarshalText failure wraps its MarshalerError instead —
	// errors.As still matches it through Unwrap.
	return &jsonMarshalTextErr{me: me}
}

func jsonSeen(seen map[any]bool, p any) bool {
	if seen[p] {
		return true
	}
	seen[p] = true
	return false
}

// jsonCycle stands in for a container revisited on the marshal path:
// its MarshalJSON raises gc's exact UnsupportedValueError ("encountered
// a cycle via <type>", naming the container gc's ptrSeen trips on)
// through the host encoder's error channel.
type jsonCycle struct{ via string }

const jsonCyclePrefix = "encountered a cycle via "

// jsonTagOpts holds the options after the name in a `json` tag.
type jsonTagOpts struct {
	omit     bool // `,omitempty`
	omitZero bool // `,omitzero`
	asStr    bool // `,string`
}

// jsonFieldKey maps a struct field to its JSON object key: the `json`
// tag's name wins, a "-" tag skips the field, `omitempty` drops empty
// values and `omitzero` zero ones on marshal, `,string` wraps scalar
// fields in quoted literals, and an absent tag falls back to the field
// name (matching encoding/json's defaulting).
func jsonFieldKey(def *runtime.TypeDef, name string) (key string, named bool, opts jsonTagOpts, skip bool) {
	if def == nil {
		return name, false, opts, false
	}
	tag, ok := def.FTags[name]
	if !ok {
		return name, false, opts, false
	}
	j := reflect.StructTag(tag).Get("json")
	if j == "-" {
		return "", false, opts, true
	}
	j, rest, _ := strings.Cut(j, ",")
	for opt := range strings.SplitSeq(rest, ",") {
		switch opt {
		case "omitempty":
			opts.omit = true
		case "omitzero":
			opts.omitZero = true
		case "string":
			opts.asStr = true
		}
	}
	if j == "" {
		// an empty name part (`json:",omitempty"`) keeps the
		// field's own name but still applies its options.
		return name, false, opts, false
	}
	return j, true, opts, false
}

// jsonFieldIsIface reports whether struct field i is declared with an
// interface type — `,string` on an interface field is ignored on
// marshal (the option keys off the declared kind, not the value's).
// The declared field type comes from the caller's FieldTypes hook —
// the same resolution field stores use, so builtin any/error
// spellings, interface literals and named interface types all answer
// through the resolved typedef's Kind. A hole typedef for an
// unresolvable declaration keeps its AST: an interface literal there
// still counts.
func jsonFieldIsIface(c runtime.FieldTyper, def *runtime.TypeDef, i int) bool {
	if c == nil {
		return false
	}
	fts, err := c.FieldTypes(def)
	if err != nil || i < 0 || i >= len(fts) {
		return false
	}
	ft := fts[i]
	if ft == nil {
		return false
	}
	if ft.Kind == runtime.KindInterface {
		return true
	}
	_, ok := runtime.TypeExpr(ft).(*ast.InterfaceType)
	return ok
}

// jsonIsEmpty mirrors encoding/json's isEmptyValue for `omitempty`:
// false, 0, "", empty/nil containers, nil pointers, and nil interfaces
// are dropped. A non-nil pointer or interface is not empty even when
// its pointee or dynamic value is the zero value.
func jsonIsEmpty(c runtime.ExprResolver, v any, td *runtime.TypeDef) bool {
	if td != nil && (td.Kind == runtime.KindPointer || jsonTypIsIface(td)) {
		return jsonIsNil(v, td)
	}
	switch x := v.(type) {
	case *runtime.Named:
		return jsonIsEmpty(c, x.V, x.Typ)
	case bool, int64, float64, string:
		return jsonZeroScalar(x)
	case *runtime.Slice:
		return len(x.Elems()) == 0
	case *runtime.Map:
		return len(x.Pairs) == 0
	case runtime.Nil, *runtime.IfaceNil, *runtime.TypedNil:
		// a func or channel is not an omissible kind: a nil one still
		// fails the marshal.
		return jsonFuncOrChanKind(c, td) == reflect.Invalid
	}
	return false
}

// orderedObject marshals struct fields in declaration order —
// encoding/json emits struct fields in source order, unlike map keys
// which it sorts, so a plain map[string]any loses the field order.
type orderedObject struct {
	keys []string
	vals []any
}

// jsonErrCtx is the bound decoder's mirror of encoding/json's
// errorContext: strct is the bare name of the root struct target (empty
// for non-struct roots — go1.27 reports Struct only for the root's own
// type), path is the field/index/key chain from the root to the node
// currently being shaped, err keeps the first type error, and errs
// collects every recorded one with its path — the reported error is
// the earliest in input order like gc (a map decode has lost it).
type jsonErrCtx struct {
	c     runtime.VMCaller
	strct string
	path  []string
	err   error
	errs  []jsonErrAt
	// keepNum is jsonDecFlags.Number: numbers of this type stay on `any`
	// targets (UseNumber);
	// strict records an error for input keys no field claims
	// (DisallowUnknownFields).
	keepNum *runtime.TypeDef
	strict  bool
	// callErrs records every non-nil error a script UnmarshalJSON /
	// UnmarshalText returned — script Values (not
	// *json.UnmarshalTypeError), each tagged with its member path. gc
	// reports the first error in INPUT order across all error kinds,
	// so each call error competes against the by-shape candidates by
	// position — a second failing member must not replace the first.
	callErrs []jsonCallErr
	// nodes tracks the member value / array element currently being
	// decoded below root — each error inherits the innermost node's
	// stream ordinal, which is what gc's sequential decoder would report
	// as "first", and its input offset.
	root  *jsonDom
	nodes []*jsonDom
	// keyEnd is the offset after the object key being parsed into a map
	// key; 0 while decoding a value.
	keyEnd int64
	// hops counts the pointers followed out of interfaces so far.
	hops int
	// fatal records a failed METHOD CALL itself (a script panic
	// surfacing as a call error) — gc lets it propagate, so it must
	// not be swallowed into by-shape decoding.
	fatal error
}

// jsonEncoder backs the bound encoding/json.Encoder: the host encoder
// writes to the script-supplied writer while Encode marshals its raw
// script arg through goJSON exactly like json.Marshal. A reflected
// Encode(v any) would see vm's host `any` projection instead — struct
// tags, Marshaler dispatch and MarshalText map keys lost, typed
// containers left unwalked, and the call's write-back replacing the
// caller's script maps. SetIndent/SetEscapeHTML forward as-is.
type jsonEncoder struct {
	c   runtime.VMCaller
	enc *json.Encoder
}

// jsonHostArg recovers the script value a host `any` argument was
// marshaled from: vm's reflect-call marshaling projects a script
// struct to an anonymous *struct{...} recorded by hostbridge.StructOrig.
// Restoring the original lets Encode apply goJSON — the projected
// struct alone would lose tags, omitempty and Marshaler dispatch.
// Container args (slices, maps) walk element-wise for nested
// projections; values with no projection pass through unchanged.
func jsonHostArg(v any) any {
	return jsonHostArgSeen(v, map[unsafe.Pointer]bool{})
}

// jsonHostArgSeen is jsonHostArg tracking live container pointers: a
// cyclic host container would otherwise recurse forever. The cycle is
// left in place — goJSONSeen's own set reports it as gc's
// UnsupportedValueError.
func jsonHostArgSeen(v any, seen map[unsafe.Pointer]bool) any {
	if orig, ok := projectedOrig(v); ok {
		return orig
	}
	switch c := v.(type) {
	case []any:
		out := make([]any, len(c))
		if len(c) > 0 {
			p := reflect.ValueOf(c).UnsafePointer()
			if seen[p] {
				return c
			}
			seen[p] = true
			defer delete(seen, p)
		}
		for i, e := range c {
			out[i] = jsonHostArgSeen(e, seen)
		}
		return out
	case map[any]any:
		out := make(map[any]any, len(c))
		if len(c) > 0 {
			p := reflect.ValueOf(c).UnsafePointer()
			if seen[p] {
				return c
			}
			seen[p] = true
			defer delete(seen, p)
		}
		for k, e := range c {
			out[k] = jsonHostArgSeen(e, seen)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(c))
		if len(c) > 0 {
			p := reflect.ValueOf(c).UnsafePointer()
			if seen[p] {
				return c
			}
			seen[p] = true
			defer delete(seen, p)
		}
		for k, e := range c {
			out[k] = jsonHostArgSeen(e, seen)
		}
		return out
	}
	return v
}

// projectedOrig reports the original script value a vm host `any`
// projection stands for — the *struct{...} structDataHost mints,
// recorded by hostbridge.StructOrig.
func projectedOrig(v any) (runtime.Value, bool) {
	return hostbridge.StructOrig(v)
}

// jsonMarshalTextErr is the MarshalText half of a script marshaler
// failure: Error renders gc's text while Unwrap hands the real
// *json.MarshalerError to errors.As.
type jsonMarshalTextErr struct {
	me *json.MarshalerError
}

// scriptReflectType is a reflect.Type stand-in carrying a script type's
// display spelling — the package's error structs need a Type, and their
// Error texts call String, and InvalidUnmarshalError's calls Kind to tell
// a pointer. Any other method panics on the embedded nil: a script that
// reads the Type field gets val, its own reflect.Type (runtime.ScriptBoxed).
type scriptReflectType struct {
	reflect.Type
	name string
	kind reflect.Kind
	val  runtime.Value
}

// scriptTypeOf describes td, spelled name in error texts. c is the VM,
// which supplies the script-side type.
func scriptTypeOf(c any, td *runtime.TypeDef, name string) scriptReflectType {
	t := scriptReflectType{name: name}
	if td != nil && td.Kind == runtime.KindPointer {
		t.kind = reflect.Pointer
	}
	r, ok := c.(runtime.TypeReflector)
	if !ok || td == nil {
		return t
	}
	t.val = r.ReflectType(td)
	if gv, ok := t.val.(*runtime.GoValue); ok {
		if k, ok := gv.V.(interface{ Kind() reflect.Kind }); ok {
			t.kind = k.Kind()
		}
	}
	return t
}

// jsonInvalidTarget is gc's error for a decode target that is not a
// non-nil pointer.
func jsonInvalidTarget(c runtime.ValTyper, target runtime.Value) error {
	td := c.TypeOf(target)
	if td == nil {
		return &json.InvalidUnmarshalError{}
	}
	return &json.InvalidUnmarshalError{Type: scriptTypeOf(c, td, runtime.DisplayName(td))}
}

// jsonMarshalResult extracts the ([]byte, error) a script MarshalJSON
// returns: ok=false when the call result is not the Marshaler shape
// (a same-named method with a different signature does not implement
// the interface, so the value falls back to by-shape encoding).
func jsonMarshalResult(r runtime.Value) (b []byte, e runtime.Value, ok bool) {
	t, isTuple := r.(*runtime.Tuple)
	if !isTuple || len(t.Elems) != 2 {
		return nil, nil, false
	}
	switch t.Elems[1].(type) {
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
	default:
		e = t.Elems[1]
	}
	b, ok = stdlib.ByteSlice(hostbridge.GoNative(t.Elems[0])), true
	return b, e, ok
}

// jsonCallMethod invokes a script unmarshaler member (UnmarshalJSON
// or UnmarshalText) with the literal bytes it should decode,
// letting a panic of the script propagate and recording a
// non-nil error return as the competing callErr at the current path.
// ok=false means the call itself blew up and decoding must stop.
func jsonCallMethod(c runtime.ScriptCaller, m runtime.Value, lit []byte, ectx *jsonErrCtx) bool {
	r, cerr := runtime.CallMethod(c, m, []runtime.Value{stdlib.ScriptVal(lit)})
	if cerr != nil {
		if ectx.fatal == nil {
			ectx.fatal = cerr
		}
		return false
	}
	if ev := jsonErrResult(r); ev != runtime.NIL {
		ectx.callErrs = append(ectx.callErrs, jsonCallErr{ev: ev, path: append([]string{}, ectx.path...), pos: ectx.posTop()})
	}
	return true
}

// jsonCallErr is one script unmarshaler's error return plus the path
// of the member it fired for — the input-order competition resolves
// it against the by-shape candidates in errs.
type jsonCallErr struct {
	ev   runtime.Value
	path []string
	pos  int
}

// jsonUnmarshalHostVal tries the UnmarshalJSON pointer method on a
// host value box: it mints an address box over a copy of the pointee
// (gc's indirect reaches pointer methods because &x is addressable),
// calls through it, then writes the new pointee back through dst.
// held is the script value carrying the Named tag the write-back
// must keep. done is false when no such method exists.
func jsonUnmarshalHostVal(v runtime.VMCaller, data []byte, pointee, held, dst runtime.Value) (runtime.Value, bool, error) {
	gv, ok := runtime.Unwrap(pointee).(*runtime.GoValue)
	if !ok {
		return nil, false, nil
	}
	rv := reflect.ValueOf(gv.V)
	if !rv.IsValid() || rv.Kind() == reflect.Pointer {
		return nil, false, nil
	}
	pv := reflect.New(rv.Type())
	pv.Elem().Set(rv)
	m, ok := runtime.IfaceMember(v, &runtime.GoValue{V: pv.Interface()}, "UnmarshalJSON")
	if !ok || !jsonUnmarshalShape(m) {
		return nil, false, nil
	}
	r, cerr := runtime.CallMethod(v, m, []runtime.Value{stdlib.ScriptVal(data)})
	if cerr != nil {
		return nil, true, cerr
	}
	var back runtime.Value = &runtime.GoValue{V: pv.Elem().Interface()}
	if n, ok := held.(*runtime.Named); ok && n.Typ != nil {
		back = runtime.Tag(n.Typ, back)
	}
	runtime.SetRef(dst, back)
	return jsonErrResult(r), true, nil
}

// jsonUnmarshalShape reports whether m spells func([]byte) error —
// the loose arity check applied before calling a script UnmarshalJSON:
// a same-named method with a different signature does not implement
// json.Unmarshaler, so its value decodes by shape. Host-callable
// methods carry no Decl and are assumed conforming.
func jsonUnmarshalShape(m runtime.Value) bool {
	b, ok := m.(*runtime.BoundMethod)
	if !ok {
		return true
	}
	if b.Fn == nil || b.Fn.Decl == nil || b.Fn.Decl.Type == nil {
		return false
	}
	ft := b.Fn.Decl.Type
	return runtime.FieldListLen(ft.Params) == 1 && runtime.FieldListLen(ft.Results) == 1 &&
		jsonBytesExpr(ft.Params.List[0].Type, b.Fn) && jsonErrorExpr(ft.Results.List[0].Type, b.Fn)
}

// jsonAllocPointee builds the pointee gc's indirect() allocates for a
// nil pointer of type ptd: a cell holding the element's zero —
// recursively a fresh cell when the element is itself a pointer, so
// **T allocates a *T pointing at a fresh T.
func jsonAllocPointee(c runtime.ElemZeroTyper, ptd *runtime.TypeDef) runtime.Value {
	if ptd == nil || ptd.Kind != runtime.KindPointer {
		return nil
	}
	z := c.ElemZero(ptd)
	if z == nil {
		return nil
	}
	if et := c.TypeOf(z); et != nil && et.Kind == runtime.KindPointer {
		inner := jsonAllocPointee(c, et)
		if inner == nil {
			return nil
		}
		return &runtime.Cell{Elem: inner}
	}
	return &runtime.Cell{Elem: z}
}

// jsonNilish reports a nil pointer/interface payload — a cell or a
// named wrapper keeps the verdict of the value it carries so a nil
// *T inside one still reads as nil.
func jsonNilish(v runtime.Value) bool {
	_, ok := stdlib.PeelNil(v)
	return ok
}

// jsonIsNil is reflect.Value.IsNil for a value v stored in a slot declared
// as td: unlike jsonNilish it stops at the first pointer, so a pointer to a
// nil slice is not nil, and neither is an interface holding a typed nil.
func jsonIsNil(v runtime.Value, td *runtime.TypeDef) bool {
	switch x := v.(type) {
	case *runtime.Named:
		return jsonIsNil(x.V, td)
	case runtime.Nil:
		return true
	case *runtime.IfaceNil, *runtime.TypedNil:
		return !jsonTypIsIface(td) || runtime.NilDeclaredTyp(x) == nil
	case *runtime.GoValue:
		rv := reflect.ValueOf(x.V)
		return !rv.IsValid() || rv.Kind() == reflect.Pointer && rv.IsNil() && !jsonTypIsIface(td)
	}
	return v == nil
}

// jsonErrResult unwraps the single `error` a script UnmarshalJSON
// returns: a nil-ish payload becomes NIL, anything else is the script
// error value itself.
func jsonErrResult(r runtime.Value) runtime.Value {
	if t, ok := r.(*runtime.Tuple); ok {
		if len(t.Elems) == 1 {
			r = t.Elems[0]
		}
	}
	switch r.(type) {
	case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		return runtime.NIL
	}
	return r
}

// priorOr keeps the previous value on a decode failure, like gc leaving
// the destination untouched at a type mismatch; without a prior the
// typedef's zero is the fallback.
//
// unmarshalRecv picks the receiver cell for a script unmarshaler
// method: a Cell prior is already the addressable decode target, a nil
// prior decodes into a fresh zero slot, and a bare value decodes through
// a cell around it — a whole-value `*u = ...` assignment in the method
// reaches the field through the returned cell.
func unmarshalRecv(prior runtime.Value, c runtime.Zeroer, td *runtime.TypeDef) (runtime.Value, *runtime.Cell) {
	switch p := prior.(type) {
	case *runtime.Cell:
		// a typaless slot stores `*t = underlying` uncoerced — the decode
		// target's declared type is td, so fill it in. Under an interface
		// p is the pointer held, whose variable has its own type.
		if p.DeclaredTyp() == nil && !jsonTypIsIface(td) {
			p.Typ = td
		}
		return p, nil
	case nil:
		cell := &runtime.Cell{Elem: c.Zero(td), Typ: td}
		return cell, cell
	default:
		// the decode slot is always addressable — a bare struct prior
		// still sees the pointer method set, like gc handing the method
		// the field's own address. Typ makes `*t = ...` coerce to the
		// declared type (e.g. []string -> a named slice type).
		cell := &runtime.Cell{Elem: prior, Typ: td}
		return cell, cell
	}
}

// jsonConvertedView returns recv as a pointer to td when prior carries another
// defined type. The target is then a converted pointer, as in
// `type plain T; json.Unmarshal(b, (*plain)(t))`, which has the methods of
// *plain and not those of *T.
func jsonConvertedView(c runtime.TypeMemberCaller, recv, prior runtime.Value, td *runtime.TypeDef) runtime.Value {
	switch prior.(type) {
	case *runtime.Struct, *runtime.Named, *runtime.Slice, *runtime.Map, *runtime.TypedNil:
	default:
		return recv
	}
	pt := c.TypeOf(prior)
	if pt == nil || pt.Name == "" || pt == td || runtime.TypIdentical(pt, td) || runtime.TypeTag(pt) == runtime.TypeTag(td) {
		return recv
	}
	return &runtime.Named{Typ: &runtime.TypeDef{Kind: runtime.KindPointer, Elem: td}, V: recv}
}

func priorOr(prior runtime.Value, c runtime.Zeroer, td *runtime.TypeDef) runtime.Value {
	if prior != nil {
		return prior
	}
	return c.Zero(td)
}

// jsonCellIsIface reports whether target is a cell declared as an
// interface type (a `var a any` slot) — gc decodes into such a slot
// itself rather than consulting the held value's UnmarshalJSON.
func jsonCellIsIface(target runtime.Value) bool {
	c, ok := target.(*runtime.Cell)
	return ok && c.DeclaredTyp() != nil && c.DeclaredTyp().Kind == runtime.KindInterface
}

// jsonIfaceHasMethods approximates gc's NumMethod>0 on an interface
// typedef: declared methods count directly; embedded elements count
// unless they are provably empty (`any` or an `interface{}` literal
// with no methods). A named or inline embed we cannot prove empty is
// treated as method-ful — matching gc for io.Reader-style embeds.
// `any` spells the builtin only until a `type any` declaration shadows
// it in the embed's scope — the shadow resolves through the typedef's
// function-local declarations first, then its declaring package's
// index (never the caller's running package, which shadows nothing).
func jsonIfaceHasMethods(td *runtime.TypeDef) bool {
	return jsonIfaceHasMethodsDepth(td, 0)
}

func jsonIfaceHasMethodsDepth(td *runtime.TypeDef, depth int) bool {
	if len(td.MReqs) != 0 {
		return true
	}
	for _, e := range td.IEmbeds {
		if jsonEmbedHasMethods(td.Pkg, td.LocalTypes, e, depth+1) {
			return true
		}
	}
	if len(td.IEmbeds) == 0 && td.Spec != nil {
		// a defined type over a non-literal spec — `type E error`
		// inherits the spec's method set.
		return jsonEmbedHasMethods(td.Pkg, td.LocalTypes, td.Spec.Type, depth+1)
	}
	return false
}

// jsonEmbedHasMethods reports whether one embedded element carries
// methods; depth bounds the shadowed-`any` resolution chain. pkg and
// locals are the scope the element's names resolve in — the typedef's
// own declaring package and function-local type table, never the
// caller's running package (which shadows nothing here). Descending
// into a package-level spec drops locals: that spec's names live at
// package scope.
func jsonEmbedHasMethods(pkg *runtime.Package, locals map[string]*runtime.TypeDef, e ast.Expr, depth int) bool {
	if depth > 16 {
		return true
	}
	switch ex := ast.Unparen(e).(type) {
	case *ast.Ident:
		if lt, ok := locals[ex.Name]; ok {
			return lt != nil && jsonIfaceHasMethodsDepth(lt, depth+1)
		}
		if pkg != nil && pkg.Index != nil {
			if tdi := runtime.ConcreteIndex(pkg.Index).Types[ex.Name]; tdi != nil && tdi.Decl != nil {
				if ts, ok := tdi.Decl.Spec.(*ast.TypeSpec); ok {
					return jsonEmbedHasMethods(pkg, nil, ts.Type, depth+1)
				}
			}
		}
		// unresolvable: the builtin `any` is empty; a bound or
		// imported named embed is conservatively method-ful —
		// matching gc for io.Reader-style embeds.
		return ex.Name != "any"
	case *ast.IndexExpr:
		return jsonEmbedHasMethods(pkg, locals, ex.X, depth+1)
	case *ast.IndexListExpr:
		// a generic instantiation keeps the origin's method set —
		// `type A = Empty[int]` resolves to Empty's spec.
		return jsonEmbedHasMethods(pkg, locals, ex.X, depth+1)
	case *ast.InterfaceType:
		if ex.Methods == nil {
			return false
		}
		for _, f := range ex.Methods.List {
			if len(f.Names) != 0 {
				return true
			}
			// an embedded element (no Names) counts only when it is
			// itself method-ful — `interface{ any }` stays empty.
			if jsonEmbedHasMethods(pkg, locals, f.Type, depth+1) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// jsonErrAt pins a recorded decode error to the field path it fired
// at — the reported error is the earliest in INPUT order like gc's
// UnmarshalTypeError, and a map[string]any decode no longer carries
// that order.
type jsonErrAt struct {
	err  error
	path []string
	pos  int
}

// posTop answers the stream ordinal of the innermost pair or element
// currently decoding; -1 outside any member (a root-level failure has
// no input position, so it competes only through record order).
func (x *jsonErrCtx) posTop() int {
	if len(x.nodes) == 0 {
		return -1
	}
	return x.nodes[len(x.nodes)-1].pos
}

// cur is the innermost value being decoded.
func (x *jsonErrCtx) cur() *jsonDom {
	if len(x.nodes) == 0 {
		return x.root
	}
	return x.nodes[len(x.nodes)-1]
}

// push enters the member or element named elem; pop leaves it.
func (x *jsonErrCtx) push(elem string, n *jsonDom) {
	x.path = append(x.path, elem)
	x.nodes = append(x.nodes, n)
}

func (x *jsonErrCtx) pop() {
	x.path = x.path[:len(x.path)-1]
	x.nodes = x.nodes[:len(x.nodes)-1]
}

// jsonInputErr picks the error whose path is earliest in the raw
// input, falling back to the first recorded when a path never matched
// a member position (e.g. a root-level failure).
func jsonInputErr(errs []jsonErrAt) error {
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0].err
	}
	best, pick := -1, errs[0]
	for _, e := range errs {
		if e.pos >= 0 && (best == -1 || e.pos < best) {
			best, pick = e.pos, e
		}
	}
	return pick.err
}

// jsonValueName is the Value half of UnmarshalTypeError — the JSON kind
// that failed to decode ("bool", "array", ...).
func jsonValueName(dec any) string {
	switch dec.(type) {
	case bool:
		return "bool"
	case string:
		return "string"
	case []any, []*jsonDom:
		return "array"
	case map[string]any, []jsonMember:
		return "object"
	default:
		return "number"
	}
}

// jsonNumLit spells a decoded float64 like the literal text encoding/json
// reports in "cannot unmarshal number <lit>": 1.5 stays 1.5, 1e30 keeps
// the lowercase-e form (FormatFloat's "1e+30" loses the plus gc omits).
func jsonNumLit(f float64) string {
	return strings.Replace(strconv.FormatFloat(f, 'g', -1, 64), "e+", "e", 1)
}

// jsonBareName is the bare declared name used for errorContext.Struct —
// "BoolSchema" for main.BoolSchema, "" for anonymous typedefs.
func jsonBareName(td *runtime.TypeDef) string {
	if td == nil {
		return ""
	}
	if i := strings.LastIndex(td.Name, "."); i >= 0 {
		return td.Name[i+1:]
	}
	return td.Name
}

// jsonFieldEntry is one JSON-visible struct field: a declared field or
// a field promoted through anonymous embeds, plus the index path that
// reaches it through the struct's nested Fields slices
// (Fields[path[0]].Fields[path[1]]...).
type jsonFieldEntry struct {
	key    string // effective JSON key (tag name or field name)
	path   []int  // index chain into nested Fields
	tagged bool   // the key came from an explicit `json:"name"`
	depth  int    // embed hops — 0 for declared fields
	jsonTagOpts
}

// jsonStructFields flattens a struct typedef into its JSON-visible
// field entries — declared fields plus fields promoted through
// anonymous embeds, in declaration order with each embed expanded in
// place. A `json:"name"`-tagged embed is a NAMED member rather than
// promoted, and `,omitempty`/`,string` options on an anonymous embed
// are ignored (the promoted fields' own tags govern). A non-struct
// embed (e.g. a named int) behaves like a named field.
func jsonStructFields(c runtime.SeqTyper, td *runtime.TypeDef) []jsonFieldEntry {
	var out []jsonFieldEntry
	// Cycle guard on type IDENTITY, not the typedef pointer: embed
	// resolution (jsonResolveTypName) can rebuild a fresh typedef per
	// hop, so `type Node struct{ *Node }` would walk forever keyed on
	// *TypeDef. The declaring TypeSpec is shared across rebuilds and
	// pins the type.
	seenTd := map[*runtime.TypeDef]bool{}
	seenTs := map[*ast.TypeSpec]bool{}
	var walk func(st *runtime.TypeDef, prefix []int, depth int)
	walk = func(st *runtime.TypeDef, prefix []int, depth int) {
		if st == nil {
			return
		}
		if st.Spec != nil {
			if seenTs[st.Spec] {
				return
			}
			seenTs[st.Spec] = true
			defer delete(seenTs, st.Spec)
		} else {
			if seenTd[st] {
				return
			}
			seenTd[st] = true
			defer delete(seenTd, st)
		}
		for i, name := range st.Fields {
			key, named, opts, skip := jsonFieldKey(st, name)
			if skip {
				continue
			}
			// encoding/json ignores unexported fields; an unexported
			// embed survives only when it is a struct (or a pointer to
			// one), whose exported fields still promote.
			if !token.IsExported(name) {
				if !jsonEmbedded(st, i) {
					continue
				}
				et := jsonEmbedShape(c, jsonEmbedTyp(c, st, i))
				if et == nil {
					continue
				}
				if _, ok := runtime.TypeExpr(et).(*ast.StructType); !ok {
					continue
				}
			}
			p := append(append(make([]int, 0, len(prefix)+1), prefix...), i)
			if jsonEmbedded(st, i) && !named {
				if et := jsonEmbedShape(c, jsonEmbedTyp(c, st, i)); et != nil {
					if _, ok := runtime.TypeExpr(et).(*ast.StructType); ok {
						walk(et, p, depth+1)
						continue
					}
				}
			}
			out = append(out, jsonFieldEntry{
				key: key, path: p, tagged: named,
				depth: depth, jsonTagOpts: opts,
			})
		}
	}
	walk(td, nil, 0)
	return out
}

// jsonEmbedded reports whether Fields[i] is an embedded (anonymous)
// field — embedded specs are indexed through EmbedIdx.
func jsonEmbedded(st *runtime.TypeDef, i int) bool {
	for _, x := range st.EmbedIdx {
		if x == i {
			return true
		}
	}
	return false
}

// jsonEmbedTyp resolves the typedef of the i'th embedded field — the
// lazily-populated Embeds table first, then the spec's type AST
// through the caller's ResolveType hook (package index, LocalTypes,
// generic binds, import selectors), falling back to the package-level
// elemTyp approximation.
func jsonEmbedTyp(c runtime.ExprResolver, st *runtime.TypeDef, i int) *runtime.TypeDef {
	for k, ei := range st.EmbedIdx {
		if ei != i {
			continue
		}
		if k < len(st.Embeds) && st.Embeds[k] != nil {
			return st.Embeds[k]
		}
		if k < len(st.EmbedSpecs) {
			return jsonResolveTypName(c, st, st.EmbedSpecs[k])
		}
	}
	return nil
}

// jsonResolveTypName resolves a type expression to a typedef detailed
// enough to walk fields over, via the caller's ResolveType hook —
// generic binds, function-local decls, package-level decls and import
// selectors all resolve the way embedded-field specs do elsewhere in
// the VM. An unresolvable expression degrades to the elemTyp
// approximation rather than dropping the field.
func jsonResolveTypName(c runtime.ExprResolver, st *runtime.TypeDef, e ast.Expr) *runtime.TypeDef {
	// A type embedding itself names the decl's own name — the decl-time
	// LocalTypes snapshot predates it and the package index only holds
	// package-level types — so peel stars/parens and compare against
	// the enclosing typedef before the hook runs.
	x := e
	for {
		if sx, ok := x.(*ast.StarExpr); ok {
			x = sx.X
			continue
		}
		if px, ok := x.(*ast.ParenExpr); ok {
			x = px.X
			continue
		}
		break
	}
	if id, ok := x.(*ast.Ident); ok && st != nil && st.Spec != nil && st.Name == id.Name {
		return st
	}
	if c != nil && st != nil {
		if td, err := c.ResolveType(st, e); err == nil && td != nil {
			return td
		}
	}
	var pkg *runtime.Package
	if st != nil {
		pkg = st.Pkg
	}
	return stdlib.ElemTyp(e, pkg)
}

// jsonPeelPtr removes pointer levels from a typedef through the
// caller's ElemOf hook — the runtime Elem link, the declared *T AST
// and named pointer types all peel the way the engine's member walks
// do. When the hook can't resolve (nil caller, missing import) the
// declared AST's immediate pointee keeps the walk terminating.
func jsonPeelPtr(c runtime.ElemTyper, td *runtime.TypeDef) *runtime.TypeDef {
	for td != nil {
		if td.Kind != runtime.KindPointer {
			if _, ok := runtime.TypeExpr(td).(*ast.StarExpr); !ok {
				return td
			}
		}
		var et *runtime.TypeDef
		if c != nil {
			if r, err := c.ElemOf(td); err == nil {
				et = r
			}
		}
		if et == nil || et == td {
			if td.Elem != nil {
				et = td.Elem
			} else if st, ok := runtime.TypeExpr(td).(*ast.StarExpr); ok {
				et = stdlib.ElemTyp(st.X, td.Pkg)
			} else {
				return td
			}
		}
		td = et
	}
	return nil
}

// jsonEmbedShape is the typedef that lists the fields of an embedded field of
// type td or *td: for `type plain T` it is the struct T is declared as.
func jsonEmbedShape(c runtime.SeqTyper, td *runtime.TypeDef) *runtime.TypeDef {
	td = jsonPeelPtr(c, td)
	for t, i := td, 0; t != nil && i < 16; i++ {
		if _, ok := runtime.TypeExpr(t).(*ast.StructType); ok {
			return t
		}
		next := jsonNextTyp(c, t)
		if next == t {
			break
		}
		t = next
	}
	return td
}

// jsonEmbedStruct steps into the embedded field at index idx of s —
// following a live embedded struct, or allocating a nil pointer
// embed's pointee the way gc allocates on decode. ok=false when the
// field holds no struct value.
func jsonEmbedStruct(c runtime.ZeroElemTyper, s *runtime.Struct, idx int, ftd *runtime.TypeDef) (*runtime.Struct, bool) {
	f := s.Fields[idx]
	if st := runtime.StructOf(f); st != nil {
		return st, true
	}
	et := jsonPeelPtr(c, ftd)
	if et == nil {
		return nil, false
	}
	nv, ok := c.Zero(et).(*runtime.Struct)
	if !ok {
		return nil, false
	}
	if pc, ok := f.(*runtime.Cell); ok {
		runtime.SetRef(pc, nv)
		return nv, true
	}
	s.Fields[idx] = &runtime.Cell{Elem: nv}
	return nv, true
}

// jsonPathTyp reports the declared type of the leaf field reached by
// path, following the same embedded-field hops as jsonPathIsIface.
func jsonPathTyp(c runtime.ShapeTyper, td *runtime.TypeDef, path []int) *runtime.TypeDef {
	cur := td
	for h := 0; h < len(path)-1; h++ {
		cur = jsonEmbedShape(c, jsonEmbedTyp(c, cur, path[h]))
		if cur == nil {
			return nil
		}
	}
	leaf := path[len(path)-1]
	if fts, err := c.FieldTypes(cur); err == nil && leaf >= 0 && leaf < len(fts) {
		return fts[leaf]
	}
	return nil
}

// jsonPathIsIface reports whether the leaf field reached by path is
// declared as an interface type — needed for `,string` marshal, which
// gc applies by declared kind.
func jsonPathIsIface(c runtime.ShapeTyper, td *runtime.TypeDef, path []int) bool {
	cur := td
	for h := 0; h < len(path)-1; h++ {
		cur = jsonEmbedShape(c, jsonEmbedTyp(c, cur, path[h]))
		if cur == nil {
			return false
		}
	}
	return jsonFieldIsIface(c, cur, path[len(path)-1])
}

// jsonDominant applies gc's dominantField reduction per JSON key:
// within the group sharing one exact key, the shallowest depth wins,
// a tagged field beats an untagged one at that depth, and a tie on
// both kills EVERY candidate in the group — the key then decodes
// nothing and marshals nothing.
func jsonDominant(ents []jsonFieldEntry) []bool {
	live := make([]bool, len(ents))
	byKey := map[string][]int{}
	for i := range ents {
		byKey[ents[i].key] = append(byKey[ents[i].key], i)
	}
	for _, cand := range byKey {
		minD := ents[cand[0]].depth
		for _, i := range cand[1:] {
			if ents[i].depth < minD {
				minD = ents[i].depth
			}
		}
		var keep []int
		for _, i := range cand {
			if ents[i].depth == minD {
				keep = append(keep, i)
			}
		}
		var tg []int
		for _, i := range keep {
			if ents[i].tagged {
				tg = append(tg, i)
			}
		}
		if len(tg) > 0 {
			keep = tg
		}
		if len(keep) == 1 {
			live[keep[0]] = true
		}
	}
	return live
}

// jsonMarshalLive keeps only the entries surviving jsonDominant — gc's
// ambiguous-key drop applies to marshaling too.
func jsonMarshalLive(ents []jsonFieldEntry) []jsonFieldEntry {
	live := jsonDominant(ents)
	out := make([]jsonFieldEntry, 0, len(ents))
	for i := range ents {
		if live[i] {
			out = append(out, ents[i])
		}
	}
	return out
}

// jsonShape converts a decoded JSON tree (map[string]any / []any /
// scalars from encoding/json) into the runtime shape a declared typedef
// expects: structs get their declared fields by json tag, numeric fields
// land as int64/float64 per the declared scalar, and slices/maps keep
// their typedef tags. A decoded value whose kind cannot go into the
// declared type records an UnmarshalTypeError-shaped failure on ectx and
// keeps prior (gc decodes past errors and preserves what was there);
// null nils pointer/slice/map/interface targets and is a no-op elsewhere.
func jsonShape(c runtime.VMCaller, node *jsonDom, td *runtime.TypeDef, prior runtime.Value, ectx *jsonErrCtx) runtime.Value {
	// `type TBis T` delegates structure to T's typedef: shape by the
	// structural typedef, then wrap the produced value in the declared
	// tag — the same shape `var b TBis` zero takes (Named{TBis, T's
	// struct}). The declared type keeps its own method set: T's methods
	// do not promote, and a method on TBis stays callable. prior and
	// typed nils already carry the declared tag.
	dec := domVal(node)
	// RawMessage captures the literal verbatim. Decode elements and map
	// values have no addressable prior storage, so the generic host-value
	// method path would otherwise leave the host zero box empty.
	if td != nil && td.Name == "encoding/json.RawMessage" && node != nil {
		return &runtime.GoValue{V: json.RawMessage(append([]byte(nil), node.raw...))}
	}
	// gc calls UnmarshalJSON on the addressable decode target and hands
	// it the ORIGINAL literal — the node's own byte span — including the
	// "null" literal. UnmarshalText fires on string literals only.
	if td != nil && node != nil && td.Name != "" {
		recv, cell := unmarshalRecv(prior, c, td)
		view := jsonConvertedView(c, recv, prior, td)
		if m, ok := runtime.IfaceMember(c, view, "UnmarshalJSON"); ok && jsonUnmarshalShape(m) {
			if !jsonCallMethod(c, m, node.raw, ectx) {
				return prior
			}
			if cell != nil {
				return cell.Value()
			}
			return prior
		}
		if rc, ok := recv.(*runtime.Cell); ok && td.HostNew != nil {
			// A host value nested in a struct field (time.Time above
			// all) has the same addressable decode target as at the root:
			// mint its pointer, call the host UnmarshalJSON, and compete
			// the method's error in input order like a script method's.
			ev, done, cerr := jsonUnmarshalHostVal(c, node.raw, rc.Value(), rc.Value(), rc)
			if cerr != nil {
				if ectx.fatal == nil {
					ectx.fatal = cerr
				}
				return prior
			}
			if done {
				if ev != runtime.NIL {
					ectx.callErrs = append(ectx.callErrs, jsonCallErr{ev: ev, path: append([]string{}, ectx.path...), pos: ectx.posTop()})
				}
				return rc.Value()
			}
		}
		if m, ok := runtime.IfaceMember(c, view, "UnmarshalText"); ok && dec != nil && jsonUnmarshalShape(m) {
			// UnmarshalJSON wins when both exist; UnmarshalText decodes
			// string literals only — gc hands the method the unquoted
			// text, and a non-string literal reports the value failing
			// for the type with gc's must-be-string cause.
			s, isStr := dec.(string)
			if !isStr {
				ectx.fail(jsonValueName(dec), td, errors.New("JSON value must be string type"))
				return priorOr(prior, c, td)
			}
			if !jsonCallMethod(c, m, []byte(s), ectx) {
				return prior
			}
			if cell != nil {
				return cell.Value()
			}
			return prior
		}
	}
	// A defined type whose underlying type is json.RawMessage does not
	// inherit RawMessage's UnmarshalJSON method. Decode it by its byte-slice
	// structure rather than by RawMessage's host method box.
	if td != nil && td.Name != "" && td.Name != "encoding/json.RawMessage" {
		if ut := jsonStructChase(c, td); ut != nil && ut.Name == "encoding/json.RawMessage" {
			cp := *td
			cp.Kind = runtime.KindSlice
			cp.Anon = &ast.ArrayType{Elt: ast.NewIdent("byte")}
			cp.Elem = runtime.BasicTypedef("byte")
			cp.HostNew = nil
			cp.HostScalar = nil
			cp.HostIdent = nil
			return jsonShapeWalk(c, node, &cp, prior, ectx)
		}
	}
	var wrap *runtime.TypeDef
	if td != nil && td.Name != "" && (td.Kind == runtime.KindNamedBasic || td.Kind == runtime.KindAlias) {
		if ut := jsonStructChase(c, td); ut != nil && ut != td {
			if ut.Kind == runtime.KindInterface || ut.IfaceBase {
				// interface-underlying names (any, `type A any`) store
				// the payload — the dynamic type decides, no tag.
				res := jsonShapeWalk(c, node, ut, prior, ectx)
				return res
			}
			cp := *ut
			cp.Name = td.Name
			cp.Pkg = td.Pkg
			if runtime.TypeExpr(&cp) == nil {
				if bn := runtime.BasicNameOf(ut); bn != "" {
					// keep the chased basic name resolvable: the
					// renamed copy's TypeExpr is empty, so a
					// `type F32 float32` target would otherwise un
					// to "F32" and skip the basic conversions.
					cp.Anon = &ast.Ident{Name: bn}
				}
			}
			wrap, td = td, &cp
		}
	}
	res := jsonShapeWalk(c, node, td, prior, ectx)
	if wrap != nil {
		if n, ok := res.(*runtime.Named); ok && n.Typ == wrap {
			return res
		}
		if tn, ok := res.(*runtime.TypedNil); ok && tn.Typ == wrap {
			return res
		}
		return runtime.Tag(wrap, res)
	}
	return res
}

func jsonShapeWalk(c runtime.VMCaller, node *jsonDom, td *runtime.TypeDef, prior runtime.Value, ectx *jsonErrCtx) runtime.Value {
	dec := domVal(node)
	if td == nil {
		return stdlib.ScriptVal(jsonDomDeep(node, ectx))
	}
	// an `any`-declared field's typedef is not KindInterface (it
	// resolves to the named `any`/`interface{}` decl) — read its
	// underlying name so the deep tree still lands, with the named
	// method probe already run above.
	isIface := td.Kind == runtime.KindInterface
	if u := jsonUnderlyingName(td); u == "any" || u == "interface{}" {
		isIface = true
	}
	if isIface {
		return jsonShapeIface(c, node, td, prior, ectx)
	}
	if dec == nil {
		switch td.Kind {
		case runtime.KindPointer, runtime.KindSlice, runtime.KindArray, runtime.KindMap:
			if stdlib.IsArrayTyp(td) {
				// gc ignores null for fixed arrays: the value stays.
				return priorOr(prior, c, td)
			}
			return c.Zero(td)
		}
		return priorOr(prior, c, td)
	}
	switch td.Kind {
	case runtime.KindStruct:
		ms, ok := dec.([]jsonMember)
		if !ok {
			ectx.fail(jsonValueName(dec), td, nil)
			return priorOr(prior, c, td)
		}
		// an existing struct decodes in place: fields the input does not
		// name keep their values, and a pointer into it stays valid.
		z, ok := jsonPriorStruct(prior, td)
		if !ok {
			z, ok = c.Zero(td).(*runtime.Struct)
		}
		if !ok {
			ectx.fail("object", td, nil)
			return priorOr(prior, c, td)
		}
		ents := jsonStructFields(c, td)
		// gc reduces each exact-name group by dominantField (dead
		// groups serve neither exact nor folded lookup), then decodes
		// members in input order: an exact-key hit wins, else the FIRST
		// surviving entry in declaration order whose name case-folds to
		// the input key. Duplicate keys each decode in turn — the later
		// occurrence writes over the earlier field, and under
		// DisallowUnknownFields every unmatched occurrence errors.
		live := jsonDominant(ents)
		exact := map[string]int{}
		for i := range ents {
			if live[i] {
				exact[ents[i].key] = i
			}
		}
		for _, mb := range ms {
			i, kok := exact[mb.key]
			if !kok {
				i = -1
				for j := range ents {
					if live[j] && strings.EqualFold(ents[j].key, mb.key) {
						i = j
						break
					}
				}
			}
			if i < 0 {
				if ectx.strict {
					ectx.errs = append(ectx.errs, jsonErrAt{
						err:  fmt.Errorf("json: unknown field %q", mb.key),
						path: append(append([]string{}, ectx.path...), mb.key),
						pos:  mb.node.pos,
					})
				}
				continue
			}
			e := &ents[i]
			// errors path on the input's member spelling like gc's
			// UnmarshalTypeError (.a, not the Go field name A).
			ectx.push(mb.key, mb.node)
			cur, curTd := z, td
			reach := true
			for h := 0; h < len(e.path)-1 && reach; h++ {
				// walk into the embedded field at path[h], allocating a
				// nil pointer embed the way gc allocates on decode.
				idx := e.path[h]
				etd := jsonEmbedTyp(c, curTd, idx)
				if etd == nil {
					etd = stdlib.FieldTypOf(curTd, idx)
				}
				next, ok := jsonEmbedStruct(c, cur, idx, etd)
				if !ok {
					reach = false
					break
				}
				cur, curTd = next, jsonEmbedShape(c, etd)
			}
			if reach {
				leaf := e.path[len(e.path)-1]
				// the field's current value is the prior: a repeated key
				// decodes into what the earlier occurrence produced.
				lpf := cur.Fields[leaf]
				// the DECLARED field typedef: an `any` field must keep
				// decoding through interface{} on a repeated key —
				// the stored value's own typedef is the earlier tree.
				var ltd *runtime.TypeDef
				if fts, err := c.FieldTypes(curTd); err == nil && leaf < len(fts) {
					ltd = fts[leaf]
				}
				if ltd == nil {
					ltd = c.TypeOf(cur.Fields[leaf])
				}
				if e.asStr {
					cur.Fields[leaf] = jsonStringOpt(c, mb.node, ltd, lpf, ectx)
				} else {
					cur.Fields[leaf] = jsonShape(c, mb.node, ltd, lpf, ectx)
				}
			}
			ectx.pop()
		}
		return z
	case runtime.KindSlice, runtime.KindArray:
		// A string decodes as base64 only for a byte SLICE — a [N]byte
		// array is a number list like any other array (gc has no
		// base64 special case for arrays).
		if s, ok := dec.(string); ok && (stdlib.ByteSliceTyp(td) || jsonSliceIsByte(c, td)) && !stdlib.IsArrayTyp(td) {
			// like gc, spare capacity of the existing slice is reused.
			var buf []byte
			if ps, ok := runtime.Unwrap(prior).(*runtime.Slice); ok {
				buf, _ = ps.Bytes()
			}
			b, err := base64.StdEncoding.AppendDecode(buf[:0], []byte(s))
			if err != nil {
				ectx.fail("string", td, err)
				return priorOr(prior, c, td)
			}
			et := c.TypeOf(c.ElemZero(td))
			if et == nil || et.Pkg == nil {
				return runtime.NewByteSlice(b, td)
			}
			elems := make([]runtime.Value, len(b)) // of a declared byte type
			for i, x := range b {
				elems[i] = runtime.Tag(et, int64(x))
			}
			return runtime.NewSlice(elems, td)
		}
		arr, ok := dec.([]*jsonDom)
		if !ok {
			ectx.fail(jsonValueName(dec), td, nil)
			return priorOr(prior, c, td)
		}
		et := c.TypeOf(c.ElemZero(td))
		if stdlib.IsArrayTyp(td) {
			// gc's fixed-array semantics: JSON positions decode into
			// the element in place (a failed position keeps the prior
			// value), positions past the JSON array reset to zero, and
			// extra JSON elements are skipped without error.
			// An existing array is written in place, so pointers to its
			// elements stay valid.
			ps, _ := runtime.Unwrap(prior).(*runtime.Slice)
			n, ok := c.ArrayLenOf(td)
			if !ok {
				n = int64(len(arr))
				if ps != nil {
					n = max(n, ps.Len())
				}
			}
			inPlace := ps != nil && !ps.Virtual() && ps.Len() == n
			var el []runtime.Value
			if !inPlace {
				el = make([]runtime.Value, n)
			}
			for i := range n {
				var ev runtime.Value
				if i < int64(len(arr)) {
					var pe runtime.Value
					if ps != nil && i < ps.Len() {
						pe = ps.Elem(i)
					}
					ev = jsonShapeElem(c, arr, int(i), et, pe, ectx)
				} else {
					ev = c.ElemZero(td)
				}
				if inPlace {
					ps.SetElem(i, ev)
				} else {
					el[i] = ev
				}
			}
			if inPlace {
				return ps
			}
			return runtime.PackElems(el, td)
		}
		return jsonShapeSlice(c, arr, td, et, prior, ectx)
	case runtime.KindMap:
		ms, ok := dec.([]jsonMember)
		if !ok {
			ectx.fail(jsonValueName(dec), td, nil)
			return priorOr(prior, c, td)
		}
		et := c.TypeOf(c.ElemZero(td))
		// gc decodes into the existing map: prior pairs stay unless a
		// decoded key overwrites them, and every holder of the map sees
		// the new ones.
		rm, ok := runtime.Unwrap(prior).(*runtime.Map)
		if !ok {
			rm = runtime.NewMap(td, false)
		}
		kt := jsonMapKeyTyp(c, td)
		for _, mb := range ms {
			// gc parses the key first: a bad key drops the whole pair and
			// wins the error slot, while a bad element still inserts the
			// fresh zero it decoded into (gc's mapElem), so the element
			// shape runs only after the key is known to fit. Members go
			// in input order — a duplicate key's later value wins.
			ectx.push(mb.key, mb.node)
			ectx.keyEnd = mb.keyEnd
			kv, kok := jsonMapKey(c, mb.key, kt, ectx)
			ectx.keyEnd = 0
			if kok {
				rm.Insert(kv, jsonShape(c, mb.node, et, nil, ectx))
			}
			ectx.pop()
		}
		return rm
	case runtime.KindPointer:
		// a non-nil pointer keeps its identity: the pointee decodes in
		// place, so every holder of the pointer sees the result.
		pc := prior
		if _, ok := runtime.Deref(pc); !ok {
			pc = &runtime.Cell{Elem: c.ElemZero(td)}
		}
		pointee, _ := runtime.Deref(pc)
		// *T implementing json.Unmarshaler decodes itself — gc
		// allocates a nil pointer first, then calls the method on it.
		if m, ok := runtime.IfaceMember(c, pc, "UnmarshalJSON"); ok && jsonUnmarshalShape(m) {
			if !jsonCallMethod(c, m, node.raw, ectx) {
				return pc
			}
			return pc
		} else if m, ok := runtime.IfaceMember(c, pc, "UnmarshalText"); ok && jsonUnmarshalShape(m) {
			s, isStr := dec.(string)
			if !isStr {
				// the pointee is already allocated, so the fresh cell
				// stays like gc's — and gc names T, not *T, in the
				// must-be-string report.
				et := c.TypeOf(pointee)
				if et == nil {
					et = td
				}
				ectx.fail(jsonValueName(dec), et, errors.New("JSON value must be string type"))
				return pc
			}
			if !jsonCallMethod(c, m, []byte(s), ectx) {
				return pc
			}
			return pc
		}
		if v := jsonShape(c, node, c.TypeOf(c.ElemZero(td)), pointee, ectx); !jsonSameStorage(v, pointee) {
			runtime.SetRef(pc, v)
		}
		return pc
	}
	return jsonScalar(c, dec, td, prior, ectx)
}

func derefTyp(td *runtime.TypeDef) *runtime.TypeDef {
	if td != nil && td.Kind == runtime.KindPointer {
		if td.Elem == nil {
			// `&v` where the pointee's typedef could not be recovered
			// (e.g. `var v any` carries an untyped iface nil) — decode
			// as `any` rather than wrapping the value in a cell.
			return nil
		}
		return td.Elem
	}
	return td
}

// IsEncoder reports whether v is the package's script-facing
// *json.Encoder box — the %T speller names it before the %T fallback.
func IsEncoder(v any) bool {
	_, ok := v.(*jsonEncoder)
	return ok
}

func (j jsonCycle) MarshalJSON() ([]byte, error) {
	return nil, &json.UnsupportedValueError{Str: jsonCyclePrefix + j.via}
}

// MarshalJSONTo writes the members into the document being encoded: an
// error below them reports its position in that document, and the
// encoder's options reach them.
func (o orderedObject) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for i, k := range o.keys {
		if err := enc.WriteToken(jsontext.String(k)); err != nil {
			return err
		}
		if err := jsonv2.MarshalEncode(enc, o.vals[i]); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ScriptMethod routes Encode around the reflect call (runtime.ScriptMethoder).
func (e *jsonEncoder) ScriptMethod(name string) (func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), bool) {
	if name != "Encode" {
		return nil, false
	}
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("json.Encoder.Encode needs 1 arg, got %d", len(args))
		}
		return stdlib.ErrVal(e.encode(v, args[0])), nil
	}, true
}

func (e *jsonEncoder) encode(c runtime.MemberShapeTyper, v runtime.Value) error {
	err := e.enc.Encode(goJSON(c, v))
	err = jsonUnwrapErr(err)
	var se *jsonScriptErr
	if errors.As(err, &se) {
		return jsonMarshalerErr(c, se)
	}
	return err
}

// Encode serves host callers holding the boxed encoder (a bound host
// func taking `interface{ Encode(any) error }`); script calls take
// ScriptMethod's raw-arg path. A script value reaches here already
// projected to its host shape, so jsonHostArg recovers the original
// before goJSON walks it.
func (e *jsonEncoder) Encode(v any) error {
	return e.encode(e.c, jsonHostArg(v))
}

func (e *jsonEncoder) SetIndent(prefix, indent string) {
	e.enc.SetIndent(prefix, indent)
}

func (e *jsonEncoder) SetEscapeHTML(on bool) {
	e.enc.SetEscapeHTML(on)
}

func (e *jsonMarshalTextErr) Error() string {
	return "json: error calling MarshalText for type " + e.me.Type.String() + ": " + e.me.Err.Error()
}

func (e *jsonMarshalTextErr) Unwrap() error { return e.me }

func (t scriptReflectType) String() string { return t.name }

func (t scriptReflectType) Kind() reflect.Kind { return t.kind }

func (t scriptReflectType) ScriptValue() runtime.Value {
	if t.val == nil {
		return &runtime.GoValue{V: t}
	}
	return t.val
}

// fail records the first type-mismatch error the way saveError does:
// later failures are ignored while decoding continues. gc has read a
// whole scalar but only the opening bracket of an object or array by
// then, and Offset says so.
func (x *jsonErrCtx) fail(value string, td *runtime.TypeDef, cause error) {
	off := x.keyEnd
	if n := x.cur(); off == 0 && n != nil {
		off = n.end
		switch n.val.(type) {
		case []jsonMember, []*jsonDom:
			off = n.start + 1
		}
	}
	x.failAt(off, value, td, cause)
}

func (x *jsonErrCtx) failAt(off int64, value string, td *runtime.TypeDef, cause error) {
	err := &json.UnmarshalTypeError{Value: value, Type: scriptTypeOf(x.c, td, runtime.DisplayName(td)), Offset: off, Err: cause}
	if len(x.path) > 0 {
		// a failure of the root itself has no field context.
		err.Struct, err.Field = x.strct, strings.Join(x.path, ".")
	}
	x.failErr(err)
}

// failErr records a ready-made error verbatim — for failures whose
// text is not an UnmarshalTypeError (e.g. the inner-literal syntax
// error of a `,string` decode into an interface field).
func (x *jsonErrCtx) failErr(err error) {
	x.errs = append(x.errs, jsonErrAt{err: err, path: append([]string{}, x.path...), pos: x.posTop()})
	if x.err == nil {
		x.err = err
	}
}

// derefTyp peels the pointer level off a value's typedef — json.Unmarshal
// decodes into the pointee, so `&cfg` (*Config) shapes as Config.

// jsonStructChase follows a named typedef's TypeExpr chain to the
// shape-giving typedef, returning it only when the chain lands on a
// structural kind — `type TBis T` where T is a struct answers T's
// typedef. Scalar and unresolvable chains return nil so the caller
// keeps the declared td (and its name).
func jsonStructChase(c runtime.ExprResolver, td *runtime.TypeDef) *runtime.TypeDef {
	for i := 0; td != nil && i < 16; i++ {
		switch td.Kind {
		case runtime.KindStruct, runtime.KindSlice, runtime.KindArray, runtime.KindMap, runtime.KindPointer, runtime.KindInterface:
			return td
		}
		rt := jsonNextTyp(c, td)
		if rt == td {
			// resolution settled on a typedef that names itself —
			// that IS the chased target (the builtin basic at the
			// end of `type F32 float32`).
			return td
		}
		td = rt
	}
	return nil
}

// jsonNextTyp is one step of a named typedef's chain: the type its
// declaration names, or nil when that is a type literal or unresolvable.
func jsonNextTyp(c runtime.ExprResolver, td *runtime.TypeDef) *runtime.TypeDef {
	e := runtime.TypeExpr(td)
	switch e.(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
	case nil:
		// a name-only typedef (a bound field spelling like
		// `type F32 float32`) resolves through its own name
		if td.Name == "" {
			return nil
		}
		e = &ast.Ident{Name: td.Name}
	default:
		return nil
	}
	rt, err := c.ResolveType(td, e)
	if err != nil {
		return nil
	}
	return rt
}

// jsonBufferArg reads the *bytes.Buffer destination Indent, Compact and
// HTMLEscape take — a generic io.Writer would diverge from gc, so the box
// must carry one.
func jsonBufferArg(v runtime.ValTyper, fn string, arg runtime.Value) (*bytes.Buffer, error) {
	dst, ok := hostbridge.GoNative(arg).(*bytes.Buffer)
	if el, isRef := runtime.Deref(arg); !ok && isRef {
		// a field's or element's address (&s.Buf) refers to the box.
		dst, ok = hostbridge.GoNative(el).(*bytes.Buffer)
	}
	if !ok {
		return nil, fmt.Errorf("json.%s needs a *bytes.Buffer dst, got %s", fn, runtime.DisplayName(v.TypeOf(arg)))
	}
	return dst, nil
}

var indentBind = &runtime.BuiltinFunc{Name: "json.Indent", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("json.Indent needs 4 args, got %d", len(args))
	}
	dst, err := jsonBufferArg(v, "Indent", args[0])
	if err != nil {
		return nil, err
	}
	err = json.Indent(dst, stdlib.ByteSlice(hostbridge.GoNative(args[1])),
		stdlib.Str(hostbridge.GoNative(args[2])), stdlib.Str(hostbridge.GoNative(args[3])))
	return stdlib.ErrVal(err), nil
}}

var compactBind = &runtime.BuiltinFunc{Name: "json.Compact", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("json.Compact needs 2 args, got %d", len(args))
	}
	dst, err := jsonBufferArg(v, "Compact", args[0])
	if err != nil {
		return nil, err
	}
	err = json.Compact(dst, stdlib.ByteSlice(hostbridge.GoNative(args[1])))
	return stdlib.ErrVal(err), nil
}}

var htmlEscapeBind = &runtime.BuiltinFunc{Name: "json.HTMLEscape", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("json.HTMLEscape needs 2 args, got %d", len(args))
	}
	dst, err := jsonBufferArg(v, "HTMLEscape", args[0])
	if err != nil {
		return nil, err
	}
	json.HTMLEscape(dst, stdlib.ByteSlice(hostbridge.GoNative(args[1])))
	return runtime.NIL, nil
}}

var marshalFunc = &runtime.BuiltinFunc{Name: "json.Marshal", Fn: marshal}

func marshal(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("json.Marshal needs 1 arg, got %d", len(args))
	}
	b, err := json.Marshal(goJSON(v, args[0]))
	err = jsonUnwrapErr(err)
	var se *jsonScriptErr
	if errors.As(err, &se) {
		return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal([]byte{}), stdlib.ErrVal(jsonMarshalerErr(v, se))}}, nil
	}
	return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(b), stdlib.ErrVal(err)}}, nil
}

// MarshalScript is json.Marshal of a script value for another binding.
func MarshalScript(vc runtime.VMCaller, x runtime.Value) ([]byte, error) {
	r, err := marshal(vc, []runtime.Value{x})
	if err != nil {
		return nil, err
	}
	t := r.(*runtime.Tuple)
	if err := hostbridge.HostErrOf(vc, t.Elems[1]); err != nil {
		return nil, err
	}
	return stdlib.ByteSlice(t.Elems[0]), nil
}
