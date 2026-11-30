package setup

import (
	_ "example.com/driver"
	"example.com/hostonly"

	"github.com/podhmo/minigo/x/testkit/testdata/setup/dep"
)

var Answer = hostonly.Answer()
var Message = message()
var DepValue = dep.Value()

func message() string { return "source" }
