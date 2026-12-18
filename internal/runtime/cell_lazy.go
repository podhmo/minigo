package runtime

// CellLazyState is the pending type and zero-value resolution of a
// preinitialized package variable. Written distinguishes a value stored
// through the early cell from the placeholder Elem carries before then.
type CellLazyState struct {
	Written     bool
	PrepareHook func(*Cell)
}

// Prepare resolves a lazy cell value once. Ordinary cells have no lazy
// state and are already prepared. The state is detached before the hook
// runs, so recursive reference-shaped walks cannot prepare the same cell
// twice and declaration data is released after the first resolution.
func (c *Cell) Prepare() {
	state := c.Lazy
	if state == nil {
		return
	}
	hook := state.PrepareHook
	c.Lazy = nil
	if hook != nil {
		hook(c)
	}
}

// MarkStore records a write that reached a lazy cell before resolution.
func (c *Cell) MarkStore() {
	if c.Lazy != nil {
		c.Lazy.Written = true
	}
}

// Value is the cell's stored value after lazy preparation.
func (c *Cell) Value() Value {
	c.Prepare()
	return c.Elem
}

// DeclaredTyp is the cell's declared type after lazy preparation.
func (c *Cell) DeclaredTyp() *TypeDef {
	c.Prepare()
	return c.Typ
}
