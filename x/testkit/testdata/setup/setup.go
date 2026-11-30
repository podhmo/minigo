package setup

import (
	_ "example.com/driver"
	"example.com/hostonly"
)

var Answer = hostonly.Answer()
var Message = message()

func message() string { return "source" }
