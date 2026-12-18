package color

import (
	"image/color"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds image/color so model singletons keep host identity when
// images cross into host encoders such as image/png.
func Install(bind stdlib.Bind) {
	tbl := imageColorGenEntries()
	tbl["Color"] = &runtime.TypeDef{Name: "image/color.Color", Kind: runtime.KindInterface, MReqs: []string{"RGBA"}}
	tbl["Model"] = &runtime.TypeDef{Name: "image/color.Model", Kind: runtime.KindInterface, MReqs: []string{"Convert"}}
	tbl["Palette"] = stdlib.HostType("image/color.Palette", func() any { return color.Palette{} })
	bind("image/color", tbl)
}
