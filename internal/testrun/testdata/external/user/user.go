// Package user imports the package under test, as external tests often do
// through a helper.
package user

import "github.com/podhmo/minigo/internal/testrun/testdata/external"

func V() int { return external.V() }

func Temp() any { return external.Temp{Deg: 3} }
