package external

// V is the system under test.
func V() int { return v }

var v = 1

// Temp is a type the internal and external tests must agree on.
type Temp struct{ Deg int }
