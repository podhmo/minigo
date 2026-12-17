// Package api is referenced only from outside the main module's packages.
package api

import _ "unsafe"

// VendorUsed is referenced from vendor/.
var VendorUsed = 1

// NestedUsed is referenced from a nested module.
var NestedUsed = 2

// NotUsed is referenced from nowhere.
var NotUsed = 3

//go:linkname Linked
func Linked() {}

// Public is API for importers outside the module.
//
//unexport:ignore
func Public() {}

//unexport:ignore
const (
	PublicA = 1
	PublicB = 2
)

var PublicVar = 1 //unexport:ignore
