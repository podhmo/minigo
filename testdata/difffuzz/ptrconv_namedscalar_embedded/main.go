package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/ptrconv_namedscalar_embedded/flagx"
)

type Config struct {
	Alias    string
	IsSecret bool
}

type App struct {
	*Config
}

func useBool(v bool) bool       { return v }
func useString(v string) string { return v }

func main() {
	config := &Config{}
	flagx.DirectBool(&config.IsSecret, true)
	flagx.DirectString(&config.Alias, "ok")
	app := &App{Config: config}
	fmt.Println(useBool(!app.Config.IsSecret))
	fmt.Println(useString(app.Config.Alias))
}
