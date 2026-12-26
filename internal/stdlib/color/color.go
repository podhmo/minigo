package color

import (
	"image/color"

	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds image/color so model singletons keep host identity when
// images cross into host encoders such as image/png.
func Install(bind stdlib.Bind) {
	tbl := imageColorGenEntries()
	tbl["Color"] = stdlib.InterfaceType[color.Color]("image/color.Color")
	tbl["Model"] = stdlib.InterfaceType[color.Model]("image/color.Model")
	tbl["Palette"] = stdlib.HostType("image/color.Palette", func() any { return color.Palette{} })
	bind("image/color", tbl)
}
