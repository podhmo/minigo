package png

import (
	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds image/png so encoding and decoding run in host code
// instead of interpreting the deflate compression pipeline.
func Install(bind stdlib.Bind) {
	bind("image/png", imagePngGenEntries())
}
