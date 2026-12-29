package sha512

import (
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind) {
	bind("crypto/sha512", cryptoSha512GenEntries())
}
