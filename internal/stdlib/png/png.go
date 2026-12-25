package png

import (
	"image/png"

	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds image/png so encoding and decoding run in host code
// instead of interpreting the deflate compression pipeline.
func Install(bind stdlib.Bind) {
	tbl := imagePngGenEntries()
	tbl["EncoderBufferPool"] = stdlib.InterfaceType[png.EncoderBufferPool]("image/png.EncoderBufferPool")
	bind("image/png", tbl)
}
