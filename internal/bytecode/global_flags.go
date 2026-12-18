package bytecode

// OpNewGlobal B operand bits.
const (
	// NewGlobalReadOnly binds a read-only cell (a const declaration).
	NewGlobalReadOnly = 1 << 0
	// NewGlobalNoInit marks a var declaration without an initializer. A
	// preinitialized cell keeps its current value: the declaration only
	// creates the zero storage and must not overwrite writes that already
	// reached it during initialization.
	NewGlobalNoInit = 1 << 1
)
