package runtime

// refKey is the comparable identity of the variable a pointer refers to:
// field idx of the struct held by the variable at base. The path to it
// identifies the variable, not the current [Struct], because an assignment
// of the whole struct replaces that object and leaves the pointer valid.
type refKey struct {
	base any // *Cell, *Struct, refKey, or the address of a slice element
	idx  int
}

// RefKey returns a comparable value that is equal for two pointers exactly
// when they refer to the same variable, however each was formed: &s.f
// twice, or &t[0] and &s[1] for t := s[1:]. A pointer whose target does not
// resolve is its own identity.
func RefKey(ref Value) any {
	if n, ok := ref.(*Named); ok {
		return RefKey(n.V)
	}
	switch r := ref.(type) {
	case *Cell:
		if first := arrayStart(r); first != nil {
			return first
		}
	case *FieldRef:
		st, idx, ok := r.Find()
		if !ok {
			if f := HostField(r); f.CanAddr() && f.CanInterface() {
				return f.Addr().Interface()
			}
			return r
		}
		if key, ok := fieldKey(r, st, idx); ok {
			return key
		}
		return refKey{st, idx}
	case *IndexRef:
		s := r.Slice()
		i, isInt := Unwrap(r.Key).(int64)
		if s == nil || !isInt || i < 0 || i >= s.Len() {
			return r
		}
		if p := s.elemPtr(i); p != nil {
			return p
		}
	case *DerefRef:
		if loc, ok := r.loc(); ok && loc != ref {
			if _, again := loc.(*DerefRef); !again {
				return RefKey(loc)
			}
		}
	}
	return ref
}

// arrayStart returns the address of the first element of the array in c,
// which is the one of the array: (*[2]byte)(s) points to it for as many
// cells as conversions, and a store to the array keeps it. It is nil when
// c holds something else.
func arrayStart(c *Cell) any {
	if c.Typ != nil && c.Typ.Kind == KindInterface {
		return nil
	}
	s, ok := Unwrap(c.Elem).(*Slice)
	if !ok || !arrayTypedef(s.Typ) || s.Len() == 0 {
		return nil
	}
	return s.elemPtr(0)
}

// fieldKey follows the path from r.Base to field idx of st, the slot r
// resolves to.
func fieldKey(r *FieldRef, st *Struct, idx int) (key refKey, ok bool) {
	cur, loc := structLoc(r.Base, nil)
	if cur == nil {
		return refKey{}, false
	}
	if cur == st {
		return refKey{loc, idx}, true
	}
	if r.Path.Len() != 0 {
		for _, i := range r.Path.indices[:r.Path.Len()-1] {
			if cur, loc = structLoc(cur.Fields[i], refKey{loc, i}); cur == nil {
				return refKey{}, false
			}
		}
		return refKey{loc, idx}, cur == st
	}
	loc = promotedLoc(cur, loc, st, 0)
	return refKey{loc, idx}, loc != nil
}

// promotedLoc finds the location of st among the embedded fields of cur.
func promotedLoc(cur *Struct, loc any, st *Struct, depth int) any {
	if cur.Def == nil || depth > 32 {
		return nil
	}
	for _, i := range cur.Def.EmbedIdx {
		if i >= len(cur.Fields) {
			continue
		}
		emb, at := structLoc(cur.Fields[i], refKey{loc, i})
		if emb == nil {
			continue
		}
		if emb == st {
			return at
		}
		if found := promotedLoc(emb, at, st, depth+1); found != nil {
			return found
		}
	}
	return nil
}

// structLoc is [StructOf] that also reports the location of the struct: at
// when v holds it by value, and the variable pointed to otherwise.
func structLoc(v Value, at any) (*Struct, any) {
	for {
		switch x := v.(type) {
		case *Struct:
			if at == nil {
				at = x
			}
			return x, at
		case *Named:
			v = x.V
			continue
		case *GoValue:
			return nil, nil
		}
		dv, ok := Deref(v)
		if !ok {
			return nil, nil
		}
		at = v
		if _, isCell := v.(*Cell); !isCell {
			at = RefKey(v)
		}
		v = dv
	}
}

// elemPtr is a pointer to the backing slot of element i, or nil when the
// slice computes its elements.
func (s *Slice) elemPtr(i int64) any {
	switch {
	case s.virtual != nil:
		return nil
	case s.byteCompact:
		return &s.bytes[i]
	}
	return &s.elems[i]
}
