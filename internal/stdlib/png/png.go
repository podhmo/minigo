package png

import (
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/runtime"
)

// Install binds image/png so encoding and decoding run in host code
// instead of interpreting the deflate compression pipeline.
func Install(bind stdlib.Bind) {
	tbl := imagePngGenEntries()
	tbl["EncoderBufferPool"] = &runtime.TypeDef{Name: "image/png.EncoderBufferPool", Kind: runtime.KindInterface, MReqs: []string{"Get", "Put"}}
	bind("image/png", tbl)
}
