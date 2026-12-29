package sha1

import (
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind) {
	bind("crypto/sha1", cryptoSha1GenEntries())
}
