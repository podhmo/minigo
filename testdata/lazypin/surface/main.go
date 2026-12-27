// Package surface offers every kind of declaration an importer can
// mention, next to an initializer that panics.
package surface

// Touched panics on package init.
var Touched = boom()

func boom() int { panic("BOOM: surface initialized") }

const N = 3

type T struct{ X int }

func (t T) M() int   { return t.X }
func (t *T) PM() int { return t.X }

type I interface{ M() int }

type Box[E any] struct{ V E }

func (b Box[E]) Get() E { return b.V }

type Fn func(T) int

func Get() int { return Touched }

func Id[E any](e E) E { return e }
