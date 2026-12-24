// The declared package name differs from the directory, so an unnamed
// import binds as oddpkg and exercises the real-name fallback.
package oddpkg

var Touched = boom()

func boom() int { panic("BOOM: oddpkg initialized") }

type T struct{ X int }

type I interface{ Kind() int }

func Get() int { return Touched }
