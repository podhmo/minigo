package minigo

import (
	"fmt"
	"go/ast"
	"reflect"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/runtime"
)

// typeIDOf computes the intern key for a typedef (M4-3a): the identity
// every synthesis path agrees on so a session interns one canonical
// TypeDef per type. See runtime.TypeID for the key shape; the rules
// here decide which typedefs collide:
//
//   - aliases are transparent — `type A = B` IS B, so the key peels to
//     the aliased declaration's.
//   - a source-declared type keys on its package path, the parse's
//     *syntax.File (re-parsing the same file makes a NEW type — the
//     source version), its declaration position, and any resolved type
//     arguments. Two instantiations of one generic declaration differ
//     only in their arguments.
//   - a host-represented type keys on the type it represents, not the
//     carrier box: HostIdent when set, else the proxy-mapped HostType
//     (timerChanBox and afterFuncTimer both key as *time.Timer), else
//     the carrier itself when it names a real type, else the bound
//     typedef's declared name — atomic.Value and atomic.Pointer share
//     the *atomicBox carrier but keep distinct declared names.
//   - an anonymous composite keys on its kind plus its element's key;
//     a composite the walk cannot decompose (func types, anonymous
//     structs and interfaces) keys on the canonical spelling instead.
func (e *Engine) typeIDOf(td *runtime.TypeDef) runtime.TypeID {
	td = e.td.PeelAliasTd(td)
	if td == nil {
		return "?"
	}
	// the key is stable once minted: a td's spec, host identity and
	// instantiation binds are fixed at construction, and the memo is
	// per-engine so a re-parse (a new *syntax.File) keys fresh anyway.
	if s, ok := e.tidMemo.Load(td); ok {
		return s.(runtime.TypeID)
	}
	id := e.typeIDOfSlow(td)
	// transient clones of one identity (a generic instantiation mints
	// a fresh descriptor per call) must not each hold a memo slot:
	// register the first under its identity and key the memo on that
	// canonical descriptor, so later clones dedupe instead of growing
	// the map for the engine's lifetime.
	if e.typeIntern != nil && id != "" && id != "?" {
		if got, ok := e.typeIntern.Lookup(id); ok {
			e.tidMemo.Store(got, id)
			return id
		}
		got := e.typeIntern.Of(id, td)
		e.tidMemo.Store(got, id)
		return id
	}
	e.tidMemo.Store(td, id)
	return id
}

func (e *Engine) typeIDOfSlow(td *runtime.TypeDef) runtime.TypeID {
	var args string
	// Spell arguments only for a named instantiation (TParams, or a
	// declared type whose TParams a copy dropped). An anonymous typedef
	// merely inherits the enclosing generic's Binds as resolution
	// context — spelling them would split `use[[]int]` inside wrap[int]
	// and wrap[string] into different identities for one type.
	if td.Binds != nil && (len(td.TParams) > 0 || td.Spec != nil) {
		// TParams gives declaration order; copies that drop it (e.g.
		// argTypedef's) still carry Binds — sort the names so an
		// instantiation always spells its arguments.
		params := td.TParams
		if len(params) == 0 {
			params = make([]string, 0, len(td.Binds))
			for n := range td.Binds {
				params = append(params, n)
			}
			slices.Sort(params)
		}
		for _, tp := range params {
			args += ";" + string(e.typeIDOf(boundTypedefOf(td.Binds[tp])))
		}
	}
	for _, ov := range td.OuterArgs {
		// a function-local generic's captured arguments are part of the
		// instantiation's identity, like gc's reflect spelling.
		args += ";" + string(e.typeIDOf(boundTypedefOf(ov)))
	}
	if td.Spec != nil {
		// source-declared: the file pointer is the source version — a
		// re-parse of the same file makes a new version of the type.
		pkg := ""
		if td.Pkg != nil {
			pkg = td.Pkg.Path
		}
		return runtime.TypeID(fmt.Sprintf("src:%s:%p:%d%s", pkg, td.File, td.Spec.Pos(), args))
	}
	if td.HostIdent != nil {
		return hostTypeID(td.HostIdent, args)
	}
	if td.Kind == runtime.KindInterface && td.Name == "error" && td.Pkg == nil {
		return "error" // a named type, unlike interface{ Error() string }
	}
	var rt0 reflect.Type
	if td.HostScalar != nil {
		rt0 = reflect.TypeOf(td.HostScalar)
	} else if td.HostNew != nil {
		rt0 = runtime.HostType(td)
	}
	if rt0 != nil {
		if rt0.Name() != "" {
			return hostTypeID(rt0, args)
		}
		// a minted named typedef's carrier is the unnamed *T box: key on
		// the element's host type so the descriptor lands under the same
		// `host:<pkgpath>:<name>` key whether or not the declared package
		// is loaded yet (the name-only fallback spells the package's
		// short name — "fs.FileMode" — which never converges on io/fs).
		if rt0.Kind() == reflect.Pointer && rt0.Elem().Name() != "" && td.Name == rt0.Elem().String() {
			return hostTypeID(rt0.Elem(), args)
		}
		// the carrier is unnamed (a *box pointer): the bound typedef's
		// declared name is the represented type's identity.
		if pkg, name, ok := splitHostName(td.Name); ok {
			return runtime.TypeID(fmt.Sprintf("host:%s:%s%s", pkg, name, args))
		}
		return hostTypeID(rt0, args)
	}
	// a *box typedef carries the whole value's carrier on its element:
	// a named host type's box IS its pointer, so the element's HostType
	// is this typedef's carrier. Proxy-map it here — *timerChanBox and
	// *afterFuncTimer both key as *time.Timer — rather than at the
	// element level, which would wrap the pointer twice (**time.Timer)
	// and collide with a real **time.Timer typedef.
	if td.Kind == runtime.KindPointer && td.Elem != nil && td.Elem.HostNew != nil {
		if ert := runtime.HostType(td.Elem); ert != nil {
			if rt := proxyHostType(ert); rt != ert {
				return hostTypeID(rt, args)
			}
		}
	}
	// an anonymous type written in a package: its tag resolves every name
	// in it. A *T stamped by a host value has the expression of its
	// canonical twin, so it converges on a source *T.
	if td.Anon != nil && td.Pkg != nil {
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", td.Kind, runtime.TypeTag(td), args))
	}
	// anonymous and named-basic composites: recurse through Elem when
	// the typedef carries one, else fall back to the canonical
	// underlying spelling (func signatures, anonymous structs).
	if td.Elem != nil {
		// the element key drops the parts the typedef has no slot
		// for — an array's length and a map's key — so composites
		// whose Anon carries them spell those parts into the id, or
		// [3]T and [4]T (and map[string]T and map[int]T) collide.
		switch td.Kind {
		case runtime.KindMap:
			if mt, isMap := td.Anon.(*ast.MapType); isMap {
				return runtime.TypeID(fmt.Sprintf("anon:%d:map[%s]%s%s", td.Kind, runtime.TypGoSpelling(mt.Key, td), e.typeIDOf(td.Elem), args))
			}
		case runtime.KindSlice, runtime.KindArray:
			if at, isArr := td.Anon.(*ast.ArrayType); isArr && at.Len != nil {
				return runtime.TypeID(fmt.Sprintf("anon:%d:[%s]%s%s", td.Kind, runtime.TypLenName(at.Len), e.typeIDOf(td.Elem), args))
			}
		}
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", td.Kind, e.typeIDOf(td.Elem), args))
	}
	if td.Name != "" && td.Pkg != nil && td.Pkg.Path != "" {
		// a declared name bound under a package: identity is the owning
		// package's path plus the name — two packages can share a
		// package-name and a type-name, and the underlying spelling
		// only describes shape.
		short := td.Name
		if i := strings.LastIndex(short, "."); i >= 0 {
			short = short[i+1:]
		}
		return runtime.TypeID(fmt.Sprintf("host:%s:%s%s", td.Pkg.Path, short, args))
	}
	s := runtime.TypUnderlyingSpelling(td)
	if s == "" {
		// no spec, no carrier, no expr, no spelling: a bare placeholder
		// descriptor — unidentifiable, so it must not intern. A lone
		// declared name is still an identity ("host:pkg:name").
		if pkg, name, ok := splitHostName(td.Name); ok {
			return runtime.TypeID(fmt.Sprintf("host:%s:%s%s", pkg, name, args))
		}
		return "?"
	}
	return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", td.Kind, s, args))
}

// internTypedef returns the session's canonical descriptor for td's
// type identity (M4-3b): the first typedef stored under td's TypeID
// wins, later equivalents are dropped. Host-stamped twins resolve to
// the engine's own typedef first (canonicalTypedef), so a stamped
// fs.DirEntry IS the source declaration. Typedefs with no stable
// identity (the "?" fallback — no Spec, no host carrier, no expr)
// pass through uninterned.
func (e *Engine) internTypedef(td *runtime.TypeDef) *runtime.TypeDef {
	if td == nil || e.typeIntern == nil {
		return td
	}
	td = e.canonicalTypedef(td)
	tid := e.typeIDOf(td)
	if tid == "" || tid == "?" {
		return td
	}
	if got, ok := e.typeIntern.Lookup(tid); ok {
		// A name-only tag interned before the carrier arrives must not
		// shadow it: the stored descriptor gains the box so the
		// canonical typedef still answers the method-set walk.
		if up := carrierUpgrade(got, td); up != got {
			e.typeIntern.Replace(tid, up)
			return up
		}
		return got
	}
	return e.typeIntern.Of(tid, td)
}

// carrierUpgrade lets a name-only twin wear the arriving descriptor's
// host box: `HostNew`/`HostScalar` are what the method-set walk and the
// tag-safety compare read, so a tag interned first would otherwise
// erase methods for every later lookup of the same type identity.
func carrierUpgrade(twin, td *runtime.TypeDef) *runtime.TypeDef {
	if twin == nil || td == nil {
		return twin
	}
	if twin.HostNew != nil || twin.HostScalar != nil {
		return twin
	}
	if td.HostNew == nil && td.HostScalar == nil {
		return twin
	}
	cp := runtime.CloneUncached(twin)
	cp.HostNew = td.HostNew
	cp.HostScalar = td.HostScalar
	return cp
}

// canonicalTypedef resolves a host-stamped twin to the engine's own
// typedef for the same type (M4-4): a Spec-less td carrying a HostIdent
// becomes the source declaration or bound typedef the engine itself
// answers, and a host-minted composite (pointer, slice, …) is rebuilt
// over the canonical element so `*fs.DirEntry` stamped by host code
// interns to the same descriptor source `*fs.DirEntry` does. Anything
// else returns unchanged.
func (e *Engine) canonicalTypedef(td *runtime.TypeDef) *runtime.TypeDef {
	// A td carrying a package IS a canonical descriptor (bound at
	// Bind, or the source declaration) — no twin to resolve, and
	// short-circuiting keeps a re-entrant Bind from deadlocking the
	// lazy package install hostTwin would trigger.
	if td == nil || td.Spec != nil || td.Pkg != nil {
		return td
	}
	if td.HostIdent != nil {
		if twin := e.hostTwin(td.HostIdent); twin != nil {
			return carrierUpgrade(twin, td)
		}
		rt := td.HostIdent
		if rt.Kind() == reflect.Pointer {
			if ert := rt.Elem(); ert.Name() != "" && ert.PkgPath() != "" {
				// an unnamed host *T stamp ([hostbridge.HostPkgElemTypedef] via
				// [hostbridge.HostNilPtrTypedef]) — the descriptor stands for *T, so
				// canonical is a pointer over T's twin, keyed like a source
				// *T descriptor.
				if et := e.hostTwin(ert); et != nil {
					return runtime.AnonPtrTypedefOf(et)
				}
			}
		}
		return td
	}
	var rt0 reflect.Type
	if td.HostScalar != nil {
		rt0 = reflect.TypeOf(td.HostScalar)
	} else if td.HostNew != nil {
		rt0 = runtime.HostType(td)
	}
	if rt0 != nil {
		// carrier-backed: the typedef represents the host type its box
		// mints — *T carriers name T — but only when the descriptor
		// names that very type: a bound Widget boxing *strings.Builder
		// represents Widget, not Builder.
		if rt0.Kind() == reflect.Pointer && rt0.Name() == "" {
			rt0 = rt0.Elem()
		}
		if rt0.Name() != "" && td.Name == rt0.String() {
			if twin := e.hostTwin(rt0); twin != nil {
				return carrierUpgrade(twin, td)
			}
		}
		return td
	}
	if td.Elem != nil && td.Name == "" && td.Anon == nil {
		et := e.canonicalTypedef(td.Elem)
		if et != td.Elem {
			if td.Kind == runtime.KindPointer && et.Pkg != nil {
				return runtime.AnonPtrTypedefOf(et)
			}
			nt := runtime.CloneUncached(td)
			nt.Elem = et
			return nt
		}
	}
	return td
}

// instKey is the compiled-instantiation cache key (M4-6b): the
// declaration and file pin the source version, the function name
// distinguishes siblings, and each bound typedef keys by its TypeID —
// inferred copies of one type share the compiled chunk — with a
// pointer fallback for typedefs whose TypeID is not computable ("?").
// A non-typedef bind cannot key an instantiation and yields "".
func (e *Engine) instKey(fn *runtime.Function) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%p|%p|%s", fn.Decl, fn.File, fn.Name)
	if !runtime.AppendTypeIDBindsKey(&b, fn.Binds, e.instBindKey) {
		return ""
	}
	return b.String()
}

// instBindKey keys one bind by TypeID, falling back to td's pointer when
// the typedef has no stable identity: two placeholders must never share
// a compiled chunk, but reusing one placeholder may.
func (e *Engine) instBindKey(td *runtime.TypeDef) (runtime.TypeID, bool) {
	if tid := e.typeIDOf(td); tid != "" && tid != "?" {
		return tid, true
	}
	return runtime.TypeID(fmt.Sprintf("@%p", td)), true
}

// boundTypedefOf unwraps a Binds value to its typedef (type arguments
// bind typedefs; anything else means the parameter is unbound).
func boundTypedefOf(v runtime.Value) *runtime.TypeDef {
	if td, ok := v.(*runtime.TypeDef); ok {
		return td
	}
	return nil
}

// hostTypeID keys a reflect.Type the represented-type way: named types
// by (PkgPath, Name), composites structurally (the kind numbers are
// runtime.TypeKind's).
func hostTypeID(rt reflect.Type, args string) runtime.TypeID {
	if rt == nil {
		return "?"
	}
	if rt.Name() != "" {
		return runtime.TypeID(fmt.Sprintf("host:%s:%s%s", rt.PkgPath(), rt.Name(), args))
	}
	switch rt.Kind() {
	case reflect.Pointer:
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", runtime.KindPointer, hostTypeID(rt.Elem(), ""), args))
	case reflect.Slice:
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", runtime.KindSlice, hostTypeID(rt.Elem(), ""), args))
	case reflect.Array:
		return runtime.TypeID(fmt.Sprintf("anon:%d:[%d]%s%s", runtime.KindArray, rt.Len(), hostTypeID(rt.Elem(), ""), args))
	case reflect.Map:
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s,%s%s", runtime.KindMap, hostTypeID(rt.Key(), ""), hostTypeID(rt.Elem(), ""), args))
	case reflect.Chan:
		return runtime.TypeID(fmt.Sprintf("anon:%d:%s%s", runtime.KindChan, hostTypeID(rt.Elem(), ""), args))
	}
	return runtime.TypeID(fmt.Sprintf("anon:-1:%s%s", rt.String(), args))
}

// splitHostName splits a bound typedef's declared "pkg/path.Name" (or a
// synthesized "pkg.Name") into package path and type name.
func splitHostName(s string) (string, string, bool) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return s[:i], s[i+1:], i+1 < len(s)
		}
		if s[i] == '[' {
			return "", "", false // generic spelling — args live in Binds
		}
	}
	return "", "", false
}

// anonPtrTypedefOf mints the canonical *T descriptor over an element
// twin: the same anonymous pointer a source `*T` resolves to — the
// expr, package and file are what a declared *T carries, so its intern
// key spells identically.
