package runtime

// StrictMemberLookup resolves base.name without converting a selection
// panic into ok=false. Callers use it only after the static method set
// promises name: a missing receiver or nil embedded provider must keep
// Go's panic instead of looking like an absent optional method.
type StrictMemberLookup interface {
	StrictMember(base Value, name string) (m Value, ok bool)
}

// HasIfaceMethod reports whether v's method set contains name. Unlike
// IfaceMember it does not require the receiver path to be selectable:
// a method promoted through a nil embedded pointer or promised by a nil
// embedded interface is still part of the type's static method set.
func HasIfaceMethod(c MemberLookup, v Value, name string) bool {
	if c == nil {
		return false
	}
	if set, unsure := c.MethodSetOf(v); set != nil {
		if set[name] {
			return true
		}
		if !unsure {
			return false
		}
	}
	_, ok := c.Member(v, name)
	return ok
}

// StrictIfaceMember resolves a method for invocation. When the static
// method set promises name and the caller offers StrictMember, selection
// panics propagate (notably a nil embedded receiver dereference) instead
// of being flattened into the absent-method shape Member returns.
func StrictIfaceMember(c MemberLookup, v Value, name string) (Value, bool) {
	if c == nil {
		return nil, false
	}
	if set, _ := c.MethodSetOf(v); set != nil && set[name] {
		if strict, ok := c.(StrictMemberLookup); ok {
			return strict.StrictMember(v, name)
		}
	}
	return c.Member(v, name)
}
