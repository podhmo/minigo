// Package stdreflect is the lazy installer for the bound "reflect"
// package (P2-12): the minireflect facade answers over runtime values;
// DeepEqual stays a VM-side script implementation (deepEql).
package stdreflect

// Package stdreflect is the lazy installer for the bound "reflect"
// package (P2-12): the minireflect facade answers over runtime values;
// DeepEqual stays a VM-side script implementation (deepEql).

import (
	stdbytes "bytes"
	"errors"
	"reflect"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// reflectHooks returns the engine's type machinery in the facade's
// hook shape — the wiring installReflect builds the reflect bind with,
// also used where intrinsics need declared-type layout (unsafe.Offsetof).
// installReflect binds the reflect facade: interpreting reflect's own
// source is a dead end (reflect.TypeOf reaches internal/abi's
// unsafe.Pointer reinterpretation, which the host-object value model
// cannot execute), so the package is backed by the minireflect facade
// over runtime values instead. DeepEqual stays on the VM-side script
// implementation. syms are the facade's (minireflect.New).
func Install(bind stdlib.Bind, syms map[string]runtime.Value) {
	syms["DeepEqual"] = &runtime.BuiltinFunc{Name: "reflect.DeepEqual", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, errors.New("reflect.DeepEqual needs 2 args")
		}
		var twin func(a, b *runtime.TypeDef) bool
		if t, ok := vc.(runtime.HostNilTwiner); ok {
			twin = t.HostNilTwin
		}
		return deepEql(args[0], args[1], twin), nil
	}}
	bind("reflect", syms)
}

type devisit struct{ a, b runtime.Value }

func deepEql(a, b runtime.Value, twin func(a, b *runtime.TypeDef) bool) bool {
	return deepEqlSeen(a, b, map[devisit]bool{}, twin)
}

func compactBytesEqual(a, b *runtime.Slice) (equal, compact bool) {
	ab, aok := a.Bytes()
	bb, bok := b.Bytes()
	if !aok || !bok {
		return false, false
	}
	// DeepEqual keeps nil and empty slices distinct. Arrays have no nil
	// header state, so the distinction applies only to slice typedefs.
	if !runtime.ArrayTypedef(a.Typ) && (ab == nil) != (bb == nil) {
		return false, true
	}
	return stdbytes.Equal(ab, bb), true
}

func deepEqlSeen(a, b runtime.Value, seen map[devisit]bool, twin func(a, b *runtime.TypeDef) bool) bool {
	a, b = runtime.PlainComplex(a), runtime.PlainComplex(b)
	for {
		// a boxed host named basic (a FileMode from os.Stat) meets
		// its source twin's value (io/fs's ModeDir) as that Named;
		// a plain uint32 stays a different type.
		a, b = runtime.TwinOperands(a, b)
		if am, at := mapOf(a); am != nil {
			if bm, bt := mapOf(b); bm != nil {
				return runtime.TypIdenticalStrict(at, bt) && sameEntries(am, bm, seen, twin)
			}
		}
		an, aNamed := a.(*runtime.Named)
		bn, bNamed := b.(*runtime.Named)
		if aNamed != bNamed {
			// a raw bound host scalar (time.Second) against a tagged one
			// (time.Duration(1e9)): compare as host values.
			hn, raw := an, b
			if bNamed {
				hn, raw = bn, a
			}
			if hn.Typ != nil && hn.Typ.HostScalar != nil {
				hv, ok := runtime.HostScalarOf(hn.Typ, hn.V)
				return ok && reflect.TypeOf(raw) == reflect.TypeOf(hv) && any(raw) == hv
			}
			// a host struct made by the host (reflect.Zero) carries no
			// tag, one that a script declared does.
			if g, ok := raw.(*runtime.GoValue); ok && hn.Typ != nil && hn.Typ.HostNew != nil {
				hg, ok := hn.V.(*runtime.GoValue)
				return ok && reflect.TypeOf(g.V) == reflect.TypeOf(hg.V) && deepEqlSeen(hg, g, seen, twin)
			}
			// reflect's setters store a string tagged as string, where
			// other code stores it bare; both have the same type.
			if bt := bareTypedef(raw); bt != nil && hn.Typ != nil && runtime.TypIdenticalStrict(hn.Typ, bt) {
				return deepEqlSeen(hn.V, raw, seen, twin)
			}
			return false
		}
		if aNamed {
			if !runtime.TypIdenticalStrict(an.Typ, bn.Typ) {
				return false
			}
			if an.Typ != nil && an.Typ.HostScalar != nil {
				// a bound host scalar's payload is either the host value
				// or still a constant (time.Duration(1e9)): compare as
				// host values.
				ha, aok := runtime.HostScalarOf(an.Typ, an.V)
				hb, bok := runtime.HostScalarOf(bn.Typ, bn.V)
				if aok && bok {
					return ha == hb
				}
			}
			a, b = runtime.FoldUint(an.V), runtime.FoldUint(bn.V)
			continue
		}
		if _, isGV := a.(*runtime.GoValue); isGV {
			// a host value is the peel's leaf — the compare below
			// reads its box; dereferencing a *T box would mint an
			// endless chain of pointee boxes.
			break
		}
		if _, isGV := b.(*runtime.GoValue); isGV {
			break
		}
		ad, aRef := runtime.Deref(a)
		bd, bRef := runtime.Deref(b)
		if aRef != bRef {
			return false
		}
		if aRef {
			// *string and *any differ even when both point to a string
			if at, bt := pointeeTyp(a), pointeeTyp(b); at != nil && bt != nil &&
				!runtime.TypIdenticalStrict(at, bt) && (twin == nil || !twin(at, bt)) {
				return false
			}
			if runtime.RefKey(a) == runtime.RefKey(b) {
				return true // whatever it points to, a func or NaN as well
			}
			a, b = ad, bd
			continue
		}
		break
	}
	if an, bn := deepNilish(a), deepNilish(b); an || bn {
		if !(an && bn) {
			return false
		}
		// an untyped nil and an empty-interface nil are just nil —
		// equal to each other; a typed nil, bare or boxed in an
		// interface (`var a any = (*T)(nil)`), carries a dynamic type
		// so only another typed nil of the same type compares equal
		// (kind + spelling — anonymous typedefs all spell "" by name —
		// or a nil host *T against its source twin's *T).
		at, bt := deepNilTyp(a), deepNilTyp(b)
		if (at == nil) != (bt == nil) {
			return false
		}
		if at != nil {
			return runtime.TypIdenticalStrict(at, bt) || (twin != nil && twin(at, bt))
		}
		return true
	}
	switch av := a.(type) {
	case *runtime.Slice:
		bs, ok := b.(*runtime.Slice)
		// both arrays and slices are runtime.Slice — the typedef's
		// spelling carries the kind and element type ([]T != [N]T).
		if !ok || av.Len() != bs.Len() || !runtime.TypIdenticalStrict(av.Typ, bs.Typ) {
			return false
		}
		if av.Virtual() || bs.Virtual() {
			// Length and element type already match; a zero-size element
			// type has exactly one value, so comparing it millions of
			// times cannot change the answer.
			return true
		}
		// An array equals itself only when its elements do; a slice does
		// even when it holds a func or NaN.
		if !stdlib.IsArrayTyp(av.Typ) {
			if same, _ := runtime.SameElemSlot(av, bs, 0, 0); av == bs || same {
				return true
			}
		}
		v := devisit{av, bs}
		if seen[v] {
			return true
		}
		seen[v] = true
		if equal, compact := compactBytesEqual(av, bs); compact {
			return equal
		}
		for i := int64(0); i < av.Len(); i++ {
			if !deepEqlSeen(av.Elem(i), bs.Elem(i), seen, twin) {
				return false
			}
		}
		return true
	case *runtime.Struct:
		bs, ok := b.(*runtime.Struct)
		// struct defs need full type identity — field names alone let
		// struct{ X int } equal struct{ X any }. Named types match
		// only the same declaration; anonymous ones compare spelling
		// (field types, tags, order).
		if !ok || !runtime.TypIdenticalStrict(av.Def, bs.Def) || len(av.Fields) != len(bs.Fields) {
			return false
		}
		if av == bs {
			return true
		}
		v := devisit{av, bs}
		if seen[v] {
			return true
		}
		seen[v] = true
		for i := range av.Fields {
			if !deepEqlSeen(av.Fields[i], bs.Fields[i], seen, twin) {
				return false
			}
		}
		return true
	case *runtime.Map:
		return false // two maps were compared above
	}
	switch runtime.Unwrap(a).(type) {
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return false // two funcs are equal only when both are nil
	}
	if as, ok := runtime.Unwrap(a).(*runtime.Slice); ok {
		if bs, ok := runtime.Unwrap(b).(*runtime.Slice); ok {
			if equal, compact := compactBytesEqual(as, bs); compact {
				return equal
			}
		}
	}
	return reflect.DeepEqual(hostbridge.GoNative(a), hostbridge.GoNative(b))
}

// sameEntries compares the contents of two maps of one type.
func sameEntries(av, bm *runtime.Map, seen map[devisit]bool, twin func(a, b *runtime.TypeDef) bool) bool {
	if len(av.Pairs) != len(bm.Pairs) {
		return false
	}
	if av == bm {
		return true
	}
	v := devisit{av, bm}
	if seen[v] {
		return true
	}
	seen[v] = true
	// keys match by the map's own equality — the canonical key in
	// Pairs — not by deep equality: two distinct pointer keys with
	// equal pointees are different keys in Go. Only the values
	// compare recursively.
	for ak, aval := range av.Pairs {
		bval, found := bm.LookupCanonical(ak)
		if !found {
			return false
		}
		if !deepEqlSeen(aval, bval, seen, twin) {
			return false
		}
	}
	return true
}

// mapOf returns the map that x holds and its type, which is that of the
// conversion for M(m) and that of the map itself for M{}.
func mapOf(x runtime.Value) (*runtime.Map, *runtime.TypeDef) {
	var td *runtime.TypeDef
	if n, ok := x.(*runtime.Named); ok {
		x, td = n.V, n.Typ
	}
	m, ok := x.(*runtime.Map)
	if !ok {
		return nil, nil
	}
	if td == nil {
		td = m.Typ
	}
	return m, td
}

// pointeeTyp is the declared type of the variable p points to, or nil when
// p does not record it.
func pointeeTyp(p runtime.Value) *runtime.TypeDef {
	if c, ok := p.(*runtime.Cell); ok {
		return c.DeclaredTyp()
	}
	return nil
}

// bareTypedef is the type of a scalar stored without a tag, or nil.
func bareTypedef(v runtime.Value) *runtime.TypeDef {
	switch v.(type) {
	case string:
		return runtime.BasicTypedef("string")
	case int64:
		return runtime.BasicTypedef("int")
	case float64:
		return runtime.BasicTypedef("float64")
	case bool:
		return runtime.BasicTypedef("bool")
	}
	return nil
}

// deepNilTyp is the dynamic type of a nil v: a typed nil's own type or
// the type boxed in an interface nil; nil for the nil interface.
func deepNilTyp(v runtime.Value) *runtime.TypeDef {
	if tn, ok := v.(*runtime.TypedNil); ok {
		return tn.Typ
	}
	return runtime.BoxedNilTyp(v)
}

// deepNilish reports whether v is any nil flavor (typed nil, iface nil,
// or the untyped nil).
func deepNilish(v runtime.Value) bool {
	switch v.(type) {
	case *runtime.TypedNil, *runtime.IfaceNil, runtime.Nil:
		return true
	}
	return v == nil || v == runtime.NIL
}

// ioAdapters bundles the env hooks the moved io package needs
// (P2-12): the declared method set and the fmt argument unwrap.
