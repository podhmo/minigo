package runtime

// Cell is a mutable slot. Every declared variable is a cell, and a
// pointer value is the *Cell it points to (or a [FieldRef], [IndexRef] or
// [DerefRef] for addresses inside other values). Read and write any of
// them with [Deref] and [SetRef].
type Cell struct {
	Elem Value
	// Typ is the declared type of the slot when one is known (`var x T`,
	// a typed parameter, a named result, new(T)): stores into the cell
	// coerce incoming values to it, giving `x = v` declaration-like checks.
	Typ *TypeDef
	// ReadOnly marks a constant binding: stores through the cell trap.
	ReadOnly bool
	// Preinit marks a package-variable cell materialized early during
	// package initialization; the variable's initializer reuses the cell
	// so an already-published address keeps denoting that variable.
	Preinit bool
	// Lazy is the pending type/zero resolution of a preinit cell.
	Lazy *CellLazyState
}
