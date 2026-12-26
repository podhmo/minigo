package external

// SetV is visible to the external test package only through the test
// variant.
func SetV(n int) { v = n }
