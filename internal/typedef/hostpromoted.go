package typedef

import (
	"go/ast"
	"maps"
	"reflect"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// ReflectMethodSet is [Resolver.MethodSet] with the methods that td
// promotes from an embedded host type, like String of
// `struct{ time.Time }`: they have the signature of the host method
// instead of a declaration.
func (r *Resolver) ReflectMethodSet(td *runtime.TypeDef) (map[string]*runtime.Function, error) {
	ms := r.MethodWalkU(td, false, map[walkKey]bool{})
	if ms == nil {
		return nil, nil
	}
	funcs := ms.Funcs
	for name, m := range ms.Members {
		if m.Via != "host" || !m.Method || len(m.Path) == 0 || !ast.IsExported(name) || funcs[name] != nil {
			continue
		}
		sig := r.hostMethodSig(td, m.Path, name)
		if sig == nil {
			continue
		}
		if len(funcs) == len(ms.Funcs) {
			funcs = maps.Clone(funcs) // the walk's result is shared
			if funcs == nil {
				funcs = map[string]*runtime.Function{}
			}
		}
		funcs[name] = &runtime.Function{Name: name, HostSig: sig}
	}
	return funcs, nil
}

// hostMethodSig is the signature, without the receiver, of the method name
// of the host type embedded in td at path. It is nil when there is none.
func (r *Resolver) hostMethodSig(td *runtime.TypeDef, path []int, name string) reflect.Type {
	for i := 0; ; i++ {
		td = r.PeelAliasTd(td)
		if td != nil && td.Kind == runtime.KindPointer && td.Spec == nil {
			et, err := r.ElemOf(td)
			if err != nil {
				return nil
			}
			td = r.PeelAliasTd(et)
		}
		if td == nil {
			return nil
		}
		if i == len(path) {
			break
		}
		if td.Kind == runtime.KindNamedBasic {
			// `type Wrap Base` has the fields of Base
			u, err := r.Underlying(td)
			if err != nil || u == nil {
				return nil
			}
			td = u
		}
		fts, err := r.FieldTypes(td)
		if err != nil || path[i] < 0 || path[i] >= len(fts) {
			return nil
		}
		td = fts[path[i]]
	}
	if td.HostNew == nil && td.HostScalar == nil {
		return nil
	}
	rt := boundType(td)
	if rt == nil {
		return nil
	}
	if rt.Kind() != reflect.Pointer && rt.Kind() != reflect.Interface {
		rt = reflect.PointerTo(rt)
	}
	key := hostMethod{rt, name}
	if sig, ok := hostMethodSigs.Load(key); ok {
		return sig.(reflect.Type)
	}
	m, ok := rt.MethodByName(name)
	if !ok {
		return nil
	}
	sig := m.Type
	if rt.Kind() != reflect.Interface {
		sig = runtime.WithoutReceiver(sig)
	}
	hostMethodSigs.Store(key, sig)
	return sig
}

type hostMethod struct {
	recv reflect.Type
	name string
}

// hostMethodSigs keeps the signatures by hostMethod: reflect takes a
// microsecond or more to build one.
var hostMethodSigs sync.Map

// boundType is the type of the box of td, which is bound to a host type: a
// pointer where a struct is boxed by its address, the type itself for a scalar.
func boundType(td *runtime.TypeDef) reflect.Type {
	if td.HostNew == nil {
		return reflect.TypeOf(td.HostScalar) // time.Duration
	}
	return runtime.HostType(td)
}
