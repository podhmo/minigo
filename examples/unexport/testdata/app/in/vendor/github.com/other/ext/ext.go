// Package ext is a vendored dependency that imports the main module back.
package ext

import "example.com/app/api"

type Opts struct{ Ambig int }

var _ = api.VendorUsed
