package color

import (
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/runtime"
)

// Install binds image/color so model singletons keep host identity when
// images cross into host encoders such as image/png.
func Install(bind stdlib.Bind) {
	tbl := imageColorGenEntries()
	tbl["Color"] = &runtime.TypeDef{Name: "image/color.Color", Kind: runtime.KindInterface, MReqs: []string{"RGBA"}}
	tbl["Model"] = &runtime.TypeDef{Name: "image/color.Model", Kind: runtime.KindInterface, MReqs: []string{"Convert"}}
	bind("image/color", tbl)
}
