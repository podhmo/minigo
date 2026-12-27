// Package counter counts initializer runs for the packages that import it.
package counter

var n int

func Hit() { n++ }

func Count() int { return n }
