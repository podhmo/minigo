// Package boundoption takes an option of encoding/json out of the package
// by name.
package boundoption

import (
	v1 "encoding/json"
	json "encoding/json/v2"
	"errors"

	"github.com/podhmo/minigo/inspect"
)

func LegacyError() bool {
	option := inspect.Value(inspect.PackageOf("encoding/json"), "ReportErrorsWithLegacySemantics")
	var dst int
	err := json.Unmarshal([]byte("{"), &dst, option(true))
	var syntax *v1.SyntaxError
	return errors.As(err, &syntax)
}
