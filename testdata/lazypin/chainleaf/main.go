package chainleaf

// Touched panics on package init — transitive type queries and untaken
// branches must leave this package un-initialized.
var Touched = boom()

func boom() int { panic("BOOM: chainleaf initialized") }

type T struct{ X int }

func Get() int { return Touched }
